package cli

import (
	"bufio"
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/model"
)

func pipePrompt(t *testing.T) (plainPrompt, net.Conn) {
	t.Helper()
	client, server := net.Pipe()
	t.Cleanup(func() {
		_ = client.Close()
		_ = server.Close()
	})
	r := &runner{env: Env{Stdin: client, Stderr: io.Discard}}
	return plainPrompt{r: r, in: bufio.NewReader(client)}, server
}

func TestReadLineCancellationInterruptsDeadlineReader(t *testing.T) {
	p, server := pipePrompt(t)
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)
	go func() {
		_, err := p.readLine(ctx)
		result <- err
	}()
	cancel()

	select {
	case err := <-result:
		if model.CodeOf(err) != model.CodeCancelled {
			t.Fatalf("readLine error = %v, want cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("readLine did not return after cancellation")
	}

	writeDone := make(chan error, 1)
	go func() {
		_, err := server.Write([]byte("next answer\n"))
		writeDone <- err
	}()
	if got, err := p.readLine(t.Context()); err != nil || got != "next answer" {
		t.Fatalf("next read = %q, %v", got, err)
	}
	if err := <-writeDone; err != nil {
		t.Fatal(err)
	}
}

func TestConfirmEULACancellationInterruptsDeadlineReader(t *testing.T) {
	p, server := pipePrompt(t)
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)
	go func() {
		_, err := p.r.confirmEULA(ctx, "https://example.test/eula")
		result <- err
	}()
	cancel()

	select {
	case err := <-result:
		if err != context.Canceled {
			t.Fatalf("confirmEULA error = %v, want context cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("confirmEULA did not return after cancellation")
	}

	writeDone := make(chan error, 1)
	go func() {
		_, err := server.Write([]byte("next answer\n"))
		writeDone <- err
	}()
	if got, err := p.readLine(t.Context()); err != nil || got != "next answer" {
		t.Fatalf("next read = %q, %v", got, err)
	}
	if err := <-writeDone; err != nil {
		t.Fatal(err)
	}
}
