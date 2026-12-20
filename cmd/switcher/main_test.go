package main

import (
	"bytes"
	"fmt"
	"testing"

	"switchacc/internal/core/version"
)

func TestHandleBrokerVersionFlag(t *testing.T) {
	var buf bytes.Buffer
	if !handleBrokerVersionFlag([]string{"--broker-version"}, &buf) {
		t.Fatal("expected --broker-version to be handled")
	}
	want := fmt.Sprintf("codex-broker %s\n", version.Version)
	if buf.String() != want {
		t.Fatalf("got %q, want %q", buf.String(), want)
	}

	buf.Reset()
	if handleBrokerVersionFlag([]string{"--version"}, &buf) {
		t.Fatal("expected --version not to be handled by handleBrokerVersionFlag")
	}
	if buf.Len() != 0 {
		t.Fatalf("expected empty output for --version, got %q", buf.String())
	}
}
