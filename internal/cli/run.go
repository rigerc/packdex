package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

const defaultCheckTimeout = 5 * time.Minute

func (r *runner) runCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run the pack locally",
		Args:  cobra.NoArgs,
		RunE:  r.help,
	}
	cmd.AddCommand(r.runServer())
	return cmd
}

func (r *runner) runServer() *cobra.Command {
	q := app.RunServerRequest{
		WorkDir: "", Check: false, AcceptEULA: false, Frozen: false, Timeout: 0, Port: 0,
		Environ: nil, Confirm: nil, Stdin: nil, Console: nil, Progress: nil,
	}
	cmd := &cobra.Command{
		Use:   "server",
		Short: "Install and start a local test server",
		Long: "Install the server side of this pack with its loader and start it, in run/server\n" +
			"or the server folder last given to install --to. With --check it starts a new\n" +
			"server in run/check, waits until it is ready, stops it and exits.\n\n" +
			"Java gets the memory and JVM flags of packdex java for the server, and the\n" +
			"estimate of packdex memory when no memory is set. The server folder's\n" +
			"user_jvm_args.txt comes after them, so its values win.",
		Args: cobra.NoArgs,
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if cmd.Flags().Changed("port") && (q.Port < 1 || q.Port > 65535) {
			return errors.New("--port must be 1 to 65535")
		}
		if cmd.Flags().Changed("timeout") && (!q.Check || q.Timeout <= 0) {
			return errors.New("--timeout needs --check and a time above zero")
		}
		return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			q.WorkDir, q.Progress = r.env.Dir, r.progress()
			q.Environ = r.env.Environ
			// With --json, stdout holds the result and nothing else.
			q.Console = r.env.Stdout
			if r.json {
				q.Console = r.env.Stderr
			}
			if !q.Check {
				q.Stdin = r.env.Stdin
			}
			// --yes does not reach this: only the user can accept the EULA.
			if r.mayAsk() {
				q.Confirm = r.confirmEULA
			}
			res, warnings, err := d.RunServer(ctx, q)
			out := Output{Data: nil, Text: nil, Warnings: warnings}
			if res.Started {
				out.Data = JSON[app.RunServerResult]{res}
			}
			if err == nil {
				out.Text = text(func(p *printer) {
					if q.Check {
						p.line("The server was ready in %.1f s and has been stopped (%s)", res.StartupSeconds, clean(res.Folder))
					}
				})
			}
			return out, err
		})
	}
	f := cmd.Flags()
	f.BoolVar(&q.Check, "check", false, "start a new server, stop it when it is ready, and exit")
	f.BoolVar(&q.AcceptEULA, "accept-eula", false, "accept Minecraft's EULA")
	f.DurationVar(&q.Timeout, "timeout", defaultCheckTimeout, "with --check: how long the server may take to be ready")
	f.IntVar(&q.Port, "port", 0, "server port (with --check: default a free one)")
	f.BoolVar(&q.Frozen, "frozen", false, "fail instead of updating a stale lock")
	return cmd
}

// confirmEULA asks on stderr; the answer is no unless it is yes. It reads byte by
// byte, so that the lines typed after it still reach the server.
func (r *runner) confirmEULA(ctx context.Context, url string) (bool, error) {
	_, _ = fmt.Fprintf(r.env.Stderr, "Minecraft's EULA: %s\nDo you accept it? [y/N] ", url)
	type answer struct {
		line string
		err  error
	}
	// What an earlier question has read ahead still counts.
	in := r.env.Stdin
	if p, ok := r.prompter.(plainPrompt); ok {
		in = p.in
	}
	done := make(chan answer, 1)
	go func() {
		var line []byte
		b := make([]byte, 1)
		for len(line) < 16 {
			n, err := in.Read(b)
			if n > 0 && b[0] == '\n' {
				break
			}
			line = append(line, b[:n]...)
			if err != nil {
				if errors.Is(err, io.EOF) {
					err = nil
				}
				done <- answer{string(line), err}
				return
			}
		}
		done <- answer{string(line), nil}
	}()
	select {
	case <-ctx.Done():
		if resetDeadline, ok := interruptRead(r.env.Stdin); ok {
			<-done
			resetDeadline()
		}
		return false, ctx.Err()
	case a := <-done:
		if a.err != nil {
			return false, &model.Error{Code: model.CodeUsage, Message: "cannot read the answer", Hint: "", Entries: nil, Err: a.err}
		}
		s := strings.ToLower(strings.TrimSpace(a.line))
		return s == "y" || s == "yes", nil
	}
}
