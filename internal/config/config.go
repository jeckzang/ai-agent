package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/viper"
)

// SkillsConfig holds skill system settings.
type SkillsConfig struct {
	Dir       string `mapstructure:"dir"`
	AutoMatch bool   `mapstructure:"auto_match"`
}

// AgentsConfig holds multi-agent system settings.
type AgentsConfig struct {
	Dir string `mapstructure:"dir"`
}

// Config is the top-level configuration struct.
type Config struct {
	LLM     LLMConfig     `mapstructure:"llm"`
	Docker  DockerConfig  `mapstructure:"docker"`
	Agent   AgentConfig   `mapstructure:"agent"`
	Storage StorageConfig `mapstructure:"storage"`
	Skills  SkillsConfig  `mapstructure:"skills"`
	Agents  AgentsConfig  `mapstructure:"agents"`
}

// LLMConfig holds LLM provider settings.
type LLMConfig struct {
	DefaultProvider string                    `mapstructure:"default_provider"`
	Providers       map[string]ProviderConfig `mapstructure:"providers"`
}

// ProviderConfig holds settings for a single LLM provider.
type ProviderConfig struct {
	BaseURL     string  `mapstructure:"base_url"`
	Model       string  `mapstructure:"model"`
	Temperature float64 `mapstructure:"temperature"`
	MaxTokens   int     `mapstructure:"max_tokens"`
	APIKey      string  `mapstructure:"api_key"`
	Think       bool    `mapstructure:"think"` // 是否启用 thinking 模式（qwen3 等模型）
}

// DockerConfig holds Docker sandbox settings.
type DockerConfig struct {
	Host           string  `mapstructure:"host"`             // Docker daemon socket (e.g. unix:///Users/xxx/.colima/default/docker.sock)
	Image          string  `mapstructure:"image"`
	Workdir        string  `mapstructure:"workdir"`
	HostMount      string  `mapstructure:"host_mount"`
	Network        string  `mapstructure:"network"`
	Memory         string  `mapstructure:"memory"`
	CPU            float64 `mapstructure:"cpu"`
	CommandTimeout int     `mapstructure:"command_timeout"` // seconds
	OutputMaxSize  int     `mapstructure:"output_max_size"`
	EnvFile        string  `mapstructure:"env_file"`        // .env 文件路径（默认 ~/.ai-agent/.env）
}

// AgentConfig holds agent behavior settings.
type AgentConfig struct {
	MaxSteps             int `mapstructure:"max_steps"`
	MaxStepIters         int `mapstructure:"max_step_iters"`
	MaxReplans           int `mapstructure:"max_replans"`
	MaxConsecutiveErrors int `mapstructure:"max_consecutive_errors"` // 连续失败次数上限，达到后提前终止步骤
	DebugTruncate        int `mapstructure:"debug_truncate"`         // debug 模式下截断长度，0 表示不截断
}

// StorageConfig holds storage settings.
type StorageConfig struct {
	DBPath string `mapstructure:"db_path"`
}

// Validate checks the Config for logical correctness.
func (c *Config) Validate() error {
	// DefaultProvider must exist in Providers map
	if _, ok := c.LLM.Providers[c.LLM.DefaultProvider]; !ok {
		return fmt.Errorf("validate config: default_provider %q not found in providers", c.LLM.DefaultProvider)
	}

	if c.Agent.MaxSteps <= 0 {
		return fmt.Errorf("validate config: agent.max_steps must be > 0, got %d", c.Agent.MaxSteps)
	}

	if c.Agent.MaxStepIters <= 0 {
		return fmt.Errorf("validate config: agent.max_step_iters must be > 0, got %d", c.Agent.MaxStepIters)
	}

	if c.Agent.MaxReplans < 0 {
		return fmt.Errorf("validate config: agent.max_replans must be >= 0, got %d", c.Agent.MaxReplans)
	}

	return nil
}

// Load reads configuration from files and environment, returning the parsed Config.
func Load() (*Config, error) {
	v := viper.New()
	v.SetConfigName("config")
	v.SetConfigType("yaml")

	// Search paths: ~/.ai-agent/ and ./configs/
	home, err := os.UserHomeDir()
	if err == nil {
		v.AddConfigPath(filepath.Join(home, ".ai-agent"))
	}
	v.AddConfigPath("./configs")

	setDefaults(v)

	// Read config file (ignore "not found" errors)
	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("reading config: %w", err)
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}

	// Expand ~ in DBPath
	cfg.Storage.DBPath = expandHome(cfg.Storage.DBPath)

	// Expand ~ in Skills.Dir
	cfg.Skills.Dir = expandHome(cfg.Skills.Dir)

	// Expand ~ in Agents.Dir
	cfg.Agents.Dir = expandHome(cfg.Agents.Dir)

	// Expand ~ in EnvFile
	cfg.Docker.EnvFile = expandHome(cfg.Docker.EnvFile)

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// setDefaults sets all default configuration values.
func setDefaults(v *viper.Viper) {
	// LLM defaults (Ollama)
	v.SetDefault("llm.default_provider", "openai")
	v.SetDefault("llm.providers.ollama.base_url", "http://localhost:11434")
	v.SetDefault("llm.providers.ollama.model", "qwen2.5:14b")
	v.SetDefault("llm.providers.ollama.temperature", 0.7)
	v.SetDefault("llm.providers.ollama.max_tokens", 4096)
	v.SetDefault("llm.providers.ollama.api_key", "")
	v.SetDefault("llm.providers.ollama.think", false)

	// OpenAI-compatible provider defaults (cc-switch on 127.0.0.1:15721)
	v.SetDefault("llm.providers.openai.base_url", "http://127.0.0.1:15721/v1")
	v.SetDefault("llm.providers.openai.model", "claude-sonnet-4.6")
	v.SetDefault("llm.providers.openai.temperature", 0.7)
	v.SetDefault("llm.providers.openai.max_tokens", 4096)
	v.SetDefault("llm.providers.openai.api_key", "")

	// Docker defaults
	v.SetDefault("docker.host", "")
	v.SetDefault("docker.image", "ubuntu:22.04")
	v.SetDefault("docker.workdir", "/workspace")
	v.SetDefault("docker.host_mount", "")
	v.SetDefault("docker.network", "bridge")
	v.SetDefault("docker.memory", "512m")
	v.SetDefault("docker.cpu", 1.0)
	v.SetDefault("docker.command_timeout", 60)
	v.SetDefault("docker.output_max_size", 10240)
	v.SetDefault("docker.env_file", "~/.ai-agent/.env")

	// Agent defaults
	v.SetDefault("agent.max_steps", 20)
	v.SetDefault("agent.max_step_iters", 10)
	v.SetDefault("agent.max_replans", 3)
	v.SetDefault("agent.max_consecutive_errors", 5)
	v.SetDefault("agent.debug_truncate", 0) // 0 = 不截断

	// Storage defaults
	v.SetDefault("storage.db_path", "~/.ai-agent/data.db")

	// Skills defaults
	v.SetDefault("skills.dir", "~/.ai-agent/skills")
	v.SetDefault("skills.auto_match", true)

	// Agents defaults
	v.SetDefault("agents.dir", "~/.ai-agent/agents")
}

// expandHome replaces a leading ~ with the user's home directory.
func expandHome(path string) string {
	if strings.HasPrefix(path, "~/") || path == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return path
		}
		return filepath.Join(home, path[1:])
	}
	return path
}

// LoadEnvFile 从指定路径加载环境变量文件。
// 文件格式为每行 KEY=VALUE，支持 # 注释和空行。
// 如果文件不存在，返回空列表（不报错）。
func LoadEnvFile(envPath string) ([]string, error) {
	if envPath == "" {
		return nil, nil
	}

	data, err := os.ReadFile(envPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read .env file: %w", err)
	}

	var envList []string
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)

		// 跳过空行和注释
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// 校验 KEY=VALUE 格式
		eqIdx := strings.Index(line, "=")
		if eqIdx <= 0 {
			return nil, fmt.Errorf(".env 文件第 %d 行格式错误（应为 KEY=VALUE）: %s", i+1, line)
		}

		key := strings.TrimSpace(line[:eqIdx])
		value := strings.TrimSpace(line[eqIdx+1:])

		// 去除 value 两端的引号（支持 KEY="value" 或 KEY='value'）
		if len(value) >= 2 {
			if (value[0] == '"' && value[len(value)-1] == '"') ||
				(value[0] == '\'' && value[len(value)-1] == '\'') {
				value = value[1 : len(value)-1]
			}
		}

		envList = append(envList, fmt.Sprintf("%s=%s", key, value))
	}

	return envList, nil
}
