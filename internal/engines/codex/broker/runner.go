package broker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"switchacc/internal/platform/proc"
)

// RunMain executes the broker using the current process arguments, environment, and stdio.
func RunMain(args []string) int {
	return RunMainWithEnv(args, os.Environ(), os.Stdin, os.Stdout, os.Stderr)
}

// RunMainWithEnv is the main broker execution entry point invoked by cmd/codex-broker.
func RunMainWithEnv(args []string, env []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if stdin == nil {
		stdin = os.Stdin
	}
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}

	selfExe, _ := os.Executable()
	realCodexPath, err := ResolveRealCodexCLI(env, selfExe)
	if err != nil {
		fmt.Fprintf(stderr, "codex-broker: %v\n", err)
		return 1
	}

	mode := ClassifyInvocation(args, env)
	childEnv := BuildChildEnv(env, realCodexPath)

	if mode == ModeMultiplex {
		return runMultiplexed(realCodexPath, args, env, childEnv, stdin, stdout, stderr)
	}
	return runPassthrough(realCodexPath, args, childEnv, stdin, stdout, stderr)
}

func runPassthrough(realCodexPath string, args []string, childEnv []string, stdin io.Reader, stdout, stderr io.Writer) int {
	cmd := exec.Command(realCodexPath, args...)
	cmd.Env = childEnv
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	tree, err := proc.StartInProcessTree(cmd)
	if err != nil {
		fmt.Fprintf(stderr, "codex-broker: start real codex failed: %v\n", err)
		return 1
	}
	defer tree.Close()

	return exitCodeFromWaitErr(cmd.Wait())
}

func runMultiplexed(realCodexPath string, args []string, parentEnv []string, childEnv []string, stdin io.Reader, stdout, stderr io.Writer) int {
	launchArgs, launchEnv := RestoreDesktopRuntimeArgsAndEnv(args, childEnv, realCodexPath)

	controlAddr := strings.TrimSpace(lookupEnvSlice(parentEnv, EnvBrokerAddr))
	token := strings.TrimSpace(lookupEnvSlice(parentEnv, EnvBrokerToken))
	codexHome := NormalizeCodexHome(lookupEnvSlice(parentEnv, "CODEX_HOME"))

	cmd := exec.Command(realCodexPath, launchArgs...)
	cmd.Env = launchEnv
	cmd.Stderr = stderr

	childStdin, err := cmd.StdinPipe()
	if err != nil {
		fmt.Fprintf(stderr, "codex-broker: create child stdin pipe failed: %v\n", err)
		return 1
	}
	childStdout, err := cmd.StdoutPipe()
	if err != nil {
		fmt.Fprintf(stderr, "codex-broker: create child stdout pipe failed: %v\n", err)
		return 1
	}

	tree, err := proc.StartInProcessTree(cmd)
	if err != nil {
		fmt.Fprintf(stderr, "codex-broker: start real codex app-server failed: %v\n", err)
		return 1
	}
	defer tree.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	go func() {
		select {
		case <-sigCh:
			cancel()
		case <-ctx.Done():
		}
	}()

	mux := NewMultiplexer(
		MultiplexerConfig{
			CodexHome: codexHome,
			BrokerPID: os.Getpid(),
			CodexPID:  cmd.Process.Pid,
			Token:     token,
		},
		stdin,
		stdout,
		childStdin,
		childStdout,
	)

	var listenerCleanup func() error
	var wg sync.WaitGroup

	if controlAddr != "" {
		ln, cleanup, listenErr := ListenControl(controlAddr)
		if listenErr != nil {
			fmt.Fprintf(stderr, "codex-broker: control listener warning (%s): %v\n", controlAddr, listenErr)
		} else {
			listenerCleanup = cleanup
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					conn, acceptErr := ln.Accept()
					if acceptErr != nil {
						if errors.Is(acceptErr, net.ErrClosed) || ctx.Err() != nil {
							return
						}
						return
					}
					wg.Add(1)
					go func(c net.Conn) {
						defer wg.Done()
						mux.ServeControlConn(ctx, c)
					}(conn)
				}
			}()
		}
	}

	_ = mux.Run(ctx)
	cancel()

	if listenerCleanup != nil {
		_ = listenerCleanup()
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	var waitErr error
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case waitErr = <-waitDone:
	case <-timer.C:
		_ = tree.Close()
		waitErr = <-waitDone
	}

	_ = tree.Close()
	wg.Wait()
	return exitCodeFromWaitErr(waitErr)
}

func exitCodeFromWaitErr(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return 1
}
