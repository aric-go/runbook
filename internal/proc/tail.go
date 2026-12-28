package proc

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// FollowOptions configures pure-Go log tailing (no external tail binary).
type FollowOptions struct {
	Path     string
	Lines    int // number of initial lines (<= 0 prints none)
	Interval time.Duration
	Out      io.Writer
	Ctx      context.Context
}

// Follow prints the last Lines lines of Path, then polls for appended bytes
// until ctx is cancelled. Partial lines and truncation/rotation are handled.
func Follow(opts FollowOptions) error {
	out := opts.Out
	if out == nil {
		out = io.Discard
	}
	if opts.Interval <= 0 {
		opts.Interval = 200 * time.Millisecond
	}
	ctx := opts.Ctx
	if ctx == nil {
		ctx = context.Background()
	}

	data, err := os.ReadFile(opts.Path)
	if err != nil {
		return err
	}

	var offset int64
	var pending []byte
	if len(data) > 0 && data[len(data)-1] == '\n' {
		for _, line := range tailBytes(data, opts.Lines) {
			fmt.Fprintln(out, line)
		}
		offset = int64(len(data))
	} else {
		lastNL := bytes.LastIndexByte(data, '\n') + 1
		if opts.Lines > 0 {
			for _, line := range tailBytes(data[:lastNL], opts.Lines-1) {
				fmt.Fprintln(out, line)
			}
			fmt.Fprintln(out, strings.TrimSuffix(string(data[lastNL:]), "\r"))
			// Re-read the partial line once its terminator arrives.
			offset = int64(lastNL)
		} else {
			offset = int64(len(data))
		}
	}

	ticker := time.NewTicker(opts.Interval)
	defer ticker.Stop()
	buf := make([]byte, 32*1024)

	for {
		select {
		case <-ctx.Done():
			if len(pending) > 0 {
				fmt.Fprintln(out, strings.TrimSuffix(string(pending), "\r"))
			}
			return nil
		case <-ticker.C:
		}

		info, err := os.Stat(opts.Path)
		if err != nil {
			if os.IsNotExist(err) {
				continue // transient rotation
			}
			return err
		}
		if info.Size() < offset {
			offset = 0
			pending = nil
		}
		if info.Size() == offset {
			continue
		}

		f, err := os.Open(opts.Path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		var chunk []byte
		for {
			n, readErr := f.ReadAt(buf, offset)
			if n > 0 {
				chunk = append(chunk, buf[:n]...)
				offset += int64(n)
			}
			if readErr == io.EOF || n < len(buf) {
				break
			}
			if readErr != nil {
				f.Close()
				return readErr
			}
		}
		f.Close()
		if len(chunk) == 0 {
			continue
		}

		all := append(pending, chunk...)
		for {
			i := bytes.IndexByte(all, '\n')
			if i < 0 {
				break
			}
			fmt.Fprintln(out, strings.TrimSuffix(string(all[:i]), "\r"))
			all = all[i+1:]
		}
		pending = append([]byte(nil), all...)
	}
}

func tailBytes(data []byte, n int) []string {
	if len(data) == 0 || n <= 0 {
		return nil
	}
	s := strings.TrimSuffix(string(data), "\n")
	s = strings.TrimSuffix(s, "\r")
	lines := strings.Split(s, "\n")
	if n < len(lines) {
		lines = lines[len(lines)-n:]
	}
	return lines
}
