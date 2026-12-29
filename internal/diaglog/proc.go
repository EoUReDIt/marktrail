package diaglog

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

// RunResult captures a spawned process outcome for diagnostics.
type RunResult struct {
	Output   []byte
	ExitCode int
	Duration time.Duration
	Err      error
}

// RunCommand runs an external command and logs process_start/process_end.
// It never panics; callers get the command result and diagnostics are best-effort.
func RunCommand(ctx context.Context, root string, meta Event, name string, args ...string) RunResult {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if meta.Cwd != "" {
		cmd.Dir = meta.Cwd
	}
	return RunCmd(ctx, root, meta, cmd)
}

// RunCmd runs a prepared exec.Cmd and logs process_start/process_end.
func RunCmd(ctx context.Context, root string, meta Event, cmd *exec.Cmd) RunResult {
	start := time.Now()
	meta.Kind = "process_start"
	meta.Status = "running"
	if meta.Timestamp == "" {
		meta.Timestamp = start.UTC().Format(time.RFC3339Nano)
	}
	if len(meta.Command) == 0 && cmd != nil {
		meta.Command = append([]string{}, cmd.Args...)
	}
	if meta.Cwd == "" && cmd != nil {
		meta.Cwd = cmd.Dir
	}
	Log(root, meta)

	out, err := cmd.CombinedOutput()
	dur := time.Since(start)
	exit := 0
	if err != nil {
		exit = -1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exit = ee.ExitCode()
		} else if ctx != nil && ctx.Err() != nil {
			exit = -1
		}
	}
	end := meta
	end.Kind = "process_end"
	end.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	end.DurationMS = dur.Milliseconds()
	end.ExitCode = IntPtr(exit)
	if cmd != nil && cmd.Process != nil {
		end.PID = cmd.Process.Pid
	}
	if err != nil {
		end.Status = "error"
		end.Error = err.Error()
		if ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			end.Status = "timeout"
		}
	} else {
		end.Status = "ok"
	}
	Log(root, end)
	return RunResult{Output: out, ExitCode: exit, Duration: dur, Err: err}
}
