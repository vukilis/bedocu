package main

import (
	"context"
	"errors"
	"log/slog"
	"testing"
)

func TestRunShutdownHooks(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	var ran []string
	hook := func(name string, err error) shutdownHook {
		return shutdownHook{name: name, fn: func(ctx context.Context) error {
			if _, ok := ctx.Deadline(); !ok {
				t.Errorf("hook %s: context has no deadline", name)
			}
			ran = append(ran, name)
			return err
		}}
	}
	// The parent context is already cancelled (as after SIGTERM); hooks must still run.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := runShutdownHooks(ctx, []shutdownHook{hook("a", boom), hook("b", nil)}, slog.New(slog.DiscardHandler))
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if len(ran) != 2 {
		t.Fatalf("ran = %v, want both hooks to run after a failure", ran)
	}
	if err := runShutdownHooks(ctx, nil, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("no hooks: %v", err)
	}
}
