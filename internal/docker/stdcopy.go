package docker

import (
	"encoding/binary"
	"io"
)

// Docker stream multiplexing protocol constants.
// Docker multiplexes stdout and stderr over a single connection using an 8-byte header:
// [stream_type(1 byte)][padding(3 bytes)][size(4 bytes big-endian)]
const (
	streamStdin  byte = 0
	streamStdout byte = 1
	streamStderr byte = 2

	headerSize = 8
)

// demuxStream reads a Docker multiplexed stream and separates stdout and stderr.
// It implements the same logic as docker/pkg/stdcopy.StdCopy.
func demuxStream(stdout, stderr io.Writer, src io.Reader) (written int64, err error) {
	header := make([]byte, headerSize)

	for {
		// Read the 8-byte header
		_, err = io.ReadFull(src, header)
		if err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return written, nil
			}
			return written, err
		}

		// Parse stream type and frame size
		streamType := header[0]
		frameSize := binary.BigEndian.Uint32(header[4:8])

		if frameSize == 0 {
			continue
		}

		// Select the destination writer based on stream type
		var dst io.Writer
		switch streamType {
		case streamStdout:
			dst = stdout
		case streamStderr:
			dst = stderr
		default:
			// For stdin or unknown types, discard
			dst = io.Discard
		}

		// Copy the frame data to the destination
		n, err := io.CopyN(dst, src, int64(frameSize))
		written += n
		if err != nil {
			return written, err
		}
	}
}
