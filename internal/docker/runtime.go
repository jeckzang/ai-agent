package docker

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/zhangzhen/ai-agent/internal/config"
)

// Runtime manages Docker container lifecycle for isolated command execution.
type Runtime struct {
	client         *client.Client
	cfg            config.DockerConfig
	commandTimeout time.Duration
}

// ExecResult holds the result of a command execution inside a container.
type ExecResult struct {
	Output   string
	Error    string
	ExitCode int
}

// NewRuntime creates a new Docker runtime with the given configuration.
func NewRuntime(cfg config.DockerConfig) (*Runtime, error) {
	opts := []client.Opt{client.WithAPIVersionNegotiation()}

	// Determine Docker host: explicit config > DOCKER_HOST env > auto-detect
	host := cfg.Host
	if host == "" {
		host = os.Getenv("DOCKER_HOST")
	}
	if host == "" {
		host = detectDockerHost()
	}

	if host != "" {
		opts = append(opts, client.WithHost(host))
	} else {
		opts = append(opts, client.FromEnv)
	}

	cli, err := client.NewClientWithOpts(opts...)
	if err != nil {
		return nil, fmt.Errorf("creating docker client: %w", err)
	}

	timeout := time.Duration(cfg.CommandTimeout) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}

	return &Runtime{
		client:         cli,
		cfg:            cfg,
		commandTimeout: timeout,
	}, nil
}

// CreateContainer creates and starts a new container, returning its ID.
// extraBinds allows mounting additional host directories (e.g. skills dir).
func (r *Runtime) CreateContainer(ctx context.Context, extraBinds ...string) (string, error) {
	memory, err := parseMemory(r.cfg.Memory)
	if err != nil {
		return "", fmt.Errorf("parsing memory limit: %w", err)
	}

	// 构建环境变量列表（viper 会将 key 转小写，这里还原为大写）
	envList := buildEnvList(r.cfg.Env)

	containerCfg := &container.Config{
		Image:      r.cfg.Image,
		Cmd:        []string{"sleep", "infinity"},
		WorkingDir: r.cfg.Workdir,
		Env:        envList,
	}

	hostCfg := &container.HostConfig{
		Resources: container.Resources{
			Memory:   memory,
			NanoCPUs: int64(r.cfg.CPU * 1e9),
		},
		NetworkMode: container.NetworkMode(r.cfg.Network),
	}

	// 收集所有 bind mounts
	var binds []string
	if r.cfg.HostMount != "" {
		binds = append(binds, fmt.Sprintf("%s:%s", r.cfg.HostMount, r.cfg.Workdir))
	}
	binds = append(binds, extraBinds...)

	if len(binds) > 0 {
		hostCfg.Binds = binds
	}

	createResult, err := r.client.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config:     containerCfg,
		HostConfig: hostCfg,
	})
	if err != nil {
		return "", fmt.Errorf("creating container: %w", err)
	}

	if _, err := r.client.ContainerStart(ctx, createResult.ID, client.ContainerStartOptions{}); err != nil {
		// Clean up the created container if start fails
		_, _ = r.client.ContainerRemove(ctx, createResult.ID, client.ContainerRemoveOptions{Force: true})
		return "", fmt.Errorf("starting container: %w", err)
	}

	return createResult.ID, nil
}

// Exec runs a command inside the specified container and returns the result.
func (r *Runtime) Exec(ctx context.Context, containerID string, command string, workdir string) (*ExecResult, error) {
	if workdir == "" {
		workdir = r.cfg.Workdir
	}

	// 构建环境变量列表（确保 exec 时也能访问）
	envList := buildEnvList(r.cfg.Env)

	execCreateResult, err := r.client.ExecCreate(ctx, containerID, client.ExecCreateOptions{
		Cmd:          []string{"sh", "-c", command},
		WorkingDir:   workdir,
		AttachStdout: true,
		AttachStderr: true,
		Env:          envList,
	})
	if err != nil {
		return nil, fmt.Errorf("creating exec: %w", err)
	}

	// Use timeout context for the execution
	execCtx, cancel := context.WithTimeout(ctx, r.commandTimeout)
	defer cancel()

	attachResult, err := r.client.ExecAttach(execCtx, execCreateResult.ID, client.ExecAttachOptions{})
	if err != nil {
		return nil, fmt.Errorf("attaching to exec: %w", err)
	}
	defer attachResult.Close()

	// Read stdout and stderr using Docker stream multiplexing protocol
	var stdout, stderr bytes.Buffer
	_, err = demuxStream(&stdout, &stderr, attachResult.Reader)
	if err != nil && err != io.EOF {
		return nil, fmt.Errorf("reading exec output: %w", err)
	}

	// Inspect to get exit code
	inspectResult, err := r.client.ExecInspect(ctx, execCreateResult.ID, client.ExecInspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("inspecting exec: %w", err)
	}

	output := stdout.String()
	errOutput := stderr.String()

	// Truncate if exceeding max size
	if r.cfg.OutputMaxSize > 0 {
		output = truncateOutput(output, r.cfg.OutputMaxSize)
		errOutput = truncateOutput(errOutput, r.cfg.OutputMaxSize)
	}

	return &ExecResult{
		Output:   output,
		Error:    errOutput,
		ExitCode: inspectResult.ExitCode,
	}, nil
}

// DestroyContainer forcefully removes the specified container.
func (r *Runtime) DestroyContainer(ctx context.Context, containerID string) error {
	_, err := r.client.ContainerRemove(ctx, containerID, client.ContainerRemoveOptions{Force: true})
	if err != nil {
		return fmt.Errorf("removing container %s: %w", containerID, err)
	}
	return nil
}

// Close closes the Docker client connection.
func (r *Runtime) Close() error {
	return r.client.Close()
}

// truncateOutput truncates the string if it exceeds maxSize, appending a truncation notice.
func truncateOutput(s string, maxSize int) string {
	if len(s) <= maxSize {
		return s
	}
	suffix := "...[output truncated]"
	if maxSize <= len(suffix) {
		return suffix[:maxSize]
	}
	return s[:maxSize-len(suffix)] + suffix
}

// parseMemory parses a memory string like "512m" or "1g" into bytes.
func parseMemory(s string) (int64, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0, fmt.Errorf("empty memory string")
	}

	// Determine the multiplier based on the suffix
	var multiplier int64
	var numStr string

	switch {
	case strings.HasSuffix(s, "g"):
		multiplier = 1024 * 1024 * 1024
		numStr = s[:len(s)-1]
	case strings.HasSuffix(s, "m"):
		multiplier = 1024 * 1024
		numStr = s[:len(s)-1]
	case strings.HasSuffix(s, "k"):
		multiplier = 1024
		numStr = s[:len(s)-1]
	default:
		// Assume bytes if no suffix
		multiplier = 1
		numStr = s
	}

	value, err := strconv.ParseInt(numStr, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parsing memory value %q: %w", s, err)
	}

	if value <= 0 {
		return 0, fmt.Errorf("memory value must be positive, got %d", value)
	}

	return value * multiplier, nil
}

// detectDockerHost tries to find a working Docker socket on the system.
// Checks common locations for Docker Desktop, Colima, Rancher Desktop, Podman, etc.
func detectDockerHost() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	// Common Docker socket paths on macOS/Linux
	candidates := []string{
		"/var/run/docker.sock",                                    // Default Docker
		filepath.Join(home, ".colima/default/docker.sock"),        // Colima default
		filepath.Join(home, ".colima/docker.sock"),                // Colima alt
		filepath.Join(home, ".rd/docker.sock"),                    // Rancher Desktop
		filepath.Join(home, ".local/share/containers/podman/machine/podman.sock"), // Podman
		"/run/user/" + fmt.Sprintf("%d", os.Getuid()) + "/podman/podman.sock",    // Podman rootless
	}

	for _, sock := range candidates {
		if _, err := os.Stat(sock); err == nil {
			return "unix://" + sock
		}
	}

	return ""
}

// buildEnvList 将 config 中的 env map 转为 Docker 的 []string 格式
// 注意：viper 解析 YAML 时会将 map key 转为小写，这里还原为大写（环境变量惯例）
func buildEnvList(env map[string]string) []string {
	if len(env) == 0 {
		return nil
	}
	list := make([]string, 0, len(env))
	for k, v := range env {
		list = append(list, fmt.Sprintf("%s=%s", strings.ToUpper(k), v))
	}
	return list
}
