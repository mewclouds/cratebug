// Package pakbridge communicates with the read-only Pakvals worker.
package pakbridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
)

const protocolVersion = 2
const maxReplySize = 64 << 20

var ErrClosed = errors.New("pakbridge: worker is closed")

// RequestError is a request rejected by the worker. The session remains usable.
type RequestError struct {
	Code    string
	Message string
}

func (e *RequestError) Error() string {
	return fmt.Sprintf("pakbridge: request rejected (%s): %s", e.Code, e.Message)
}

// Bridge owns one worker. Requests are serialized; a cancelled or broken request closes the session.
type Bridge struct {
	gate    chan struct{}
	command *exec.Cmd
	input   io.WriteCloser
	output  *bufio.Reader
	closed  bool
	nextID  uint64
	version string
}

// LocateWorker finds the Pakvals executable: $PAKVALS_EXE, beside the
// running executable, in the working folder, then on PATH. The working
// folder covers `go run`, whose executable lives in the build cache.
func LocateWorker() (string, error) {
	if path := os.Getenv("PAKVALS_EXE"); path != "" {
		return path, nil
	}
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("pakbridge: find Pakvals: %w", err)
	}
	name := "Pakvals"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	beside := func(dir string) (string, error) {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		switch {
		case err == nil && !info.IsDir():
			return path, nil
		case err != nil && !os.IsNotExist(err):
			return "", fmt.Errorf("pakbridge: find Pakvals: %w", err)
		}
		return "", nil
	}
	if path, err := beside(filepath.Dir(executable)); err != nil || path != "" {
		return path, err
	}
	if working, err := os.Getwd(); err == nil {
		if path, err := beside(working); err != nil || path != "" {
			return path, err
		}
	}
	if path, err := exec.LookPath(name); err == nil {
		return path, nil
	}
	return "", fmt.Errorf("find %s: %w", name, os.ErrNotExist)
}

// Start launches executable and checks its protocol version. The caller must close the bridge.
func Start(ctx context.Context, executable string) (*Bridge, error) {
	cmd := exec.Command(executable)
	hideWindow(cmd)
	return StartCommand(ctx, cmd)
}

// StartCommand launches a configured command, for example with a worker-specific environment.
// The command must not have stdin or stdout configured.
func StartCommand(ctx context.Context, cmd *exec.Cmd) (*Bridge, error) {
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("pakbridge: stdin: %w", err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, fmt.Errorf("pakbridge: stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		input.Close()
		output.Close()
		return nil, fmt.Errorf("pakbridge: start: %w", err)
	}
	b := &Bridge{gate: make(chan struct{}, 1), command: cmd, input: input, output: bufio.NewReader(output)}
	b.gate <- struct{}{}
	var version struct {
		WorkerVersion   string `json:"worker_version"`
		ProtocolVersion int    `json:"protocol_version"`
	}
	if err := b.call(ctx, "version", nil, &version); err != nil {
		return nil, errors.Join(err, b.Close())
	}
	if version.ProtocolVersion != protocolVersion || version.WorkerVersion == "" {
		return nil, errors.Join(fmt.Errorf("pakbridge: incompatible protocol %d (expected %d)", version.ProtocolVersion, protocolVersion), b.Close())
	}
	b.version = version.WorkerVersion
	return b, nil
}

func (b *Bridge) WorkerVersion() string { return b.version }

// Inspect sends absolute file paths. Nil and empty listings in the reply are distinct:
// nil means unavailable; a non-nil empty slice means the listing was read and is empty.
func (b *Bridge) Inspect(ctx context.Context, files []string) (Report, error) {
	if files == nil {
		files = []string{}
	}
	var report Report
	if err := b.call(ctx, "inspect_bundles", files, &report); err != nil {
		return Report{}, err
	}
	return report, nil
}

func (b *Bridge) call(ctx context.Context, operation string, files []string, result any) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-b.gate:
	}
	defer func() { b.gate <- struct{}{} }()
	if b.closed {
		return ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	id := strconv.FormatUint(b.nextID, 10)
	b.nextID++
	request := struct {
		ID        string   `json:"id"`
		Operation string   `json:"operation"`
		Files     []string `json:"files,omitempty"`
	}{id, operation, files}
	// Empty files are a valid inspection request and must not be omitted.
	var data []byte
	var err error
	if operation == "inspect_bundles" {
		data, err = json.Marshal(struct {
			ID        string   `json:"id"`
			Operation string   `json:"operation"`
			Files     []string `json:"files"`
		}{id, operation, files})
	} else {
		data, err = json.Marshal(request)
	}
	if err != nil {
		return fmt.Errorf("pakbridge: encode request: %w", err)
	}
	type response struct {
		data []byte
		err  error
	}
	done := make(chan response, 1)
	go func() {
		request := append(data, '\n')
		written, err := b.input.Write(request)
		if err == nil && written != len(request) {
			err = io.ErrShortWrite
		}
		if err != nil {
			done <- response{err: err}
			return
		}
		line, err := readReply(b.output)
		done <- response{data: line, err: err}
	}()
	var reply response
	select {
	case reply = <-done:
	case <-ctx.Done():
		stopErr := b.stop()
		<-done
		return errors.Join(ctx.Err(), stopErr)
	}
	if reply.err != nil {
		return errors.Join(fmt.Errorf("pakbridge: worker I/O: %w", reply.err), b.stop())
	}
	var envelope struct {
		ID      string `json:"id"`
		Type    string `json:"type"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(reply.data, &envelope); err != nil {
		return errors.Join(fmt.Errorf("pakbridge: decode response: %w", err), b.stop())
	}
	if envelope.ID != id {
		return errors.Join(fmt.Errorf("pakbridge: response ID %q, expected %q", envelope.ID, id), b.stop())
	}
	if envelope.Type == "error" && envelope.Code != "" {
		return &RequestError{Code: envelope.Code, Message: envelope.Message}
	}
	if envelope.Type != "result" {
		return errors.Join(errors.New("pakbridge: invalid response type"), b.stop())
	}
	if err := json.Unmarshal(reply.data, result); err != nil {
		return errors.Join(fmt.Errorf("pakbridge: decode result: %w", err), b.stop())
	}
	if report, ok := result.(*Report); ok {
		if err := report.validate(); err != nil {
			return errors.Join(err, b.stop())
		}
	}
	return nil
}

func readReply(reader *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		part, err := reader.ReadSlice('\n')
		if len(line)+len(part) > maxReplySize {
			return nil, errors.New("response exceeds size limit")
		}
		line = append(line, part...)
		if err == nil {
			return line, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}

// Close stops and reaps the worker. It is safe to call more than once.
func (b *Bridge) Close() error {
	<-b.gate
	defer func() { b.gate <- struct{}{} }()
	return b.stop()
}

func (b *Bridge) stop() error {
	if b.closed {
		return nil
	}
	b.closed = true
	// Kill before waiting: the worker may be blocked on a pipe.
	err := b.command.Process.Kill()
	killed := err == nil
	if errors.Is(err, os.ErrProcessDone) {
		err = nil
	}
	if err != nil {
		return fmt.Errorf("pakbridge: stop worker: %w", err)
	}
	waitErr := b.command.Wait()
	var exitErr *exec.ExitError
	if waitErr != nil && !(killed && errors.As(waitErr, &exitErr)) {
		return fmt.Errorf("pakbridge: wait: %w", waitErr)
	}
	return nil
}
