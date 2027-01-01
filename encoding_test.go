package bazeldebug_test

import (
	"bytes"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"

	bazeldebug "github.com/albertocavalcante/bazel-debug-go"
)

// Bazel holds strings as raw UTF-8 bytes, one byte per character, and sends
// them in that form. latin1 is the spelling it uses for s on the wire.
func latin1(s string) string {
	r := make([]rune, len(s))
	for i := range len(s) {
		r[i] = rune(s[i])
	}
	return string(r)
}

func TestRequestStringsUseBazelEncoding(t *testing.T) {
	const path, expr = "/tmp/ws/josé/defs.bzl", `name == "日本"`
	reqs := []*bazeldebug.DebugRequest{
		{SetBreakpoints: &bazeldebug.SetBreakpointsRequest{Breakpoints: []bazeldebug.ProtoBreakpoint{{
			Location:   &bazeldebug.ProtoLocation{Path: path, LineNumber: 5},
			Expression: expr,
		}}}},
		{Evaluate: &bazeldebug.EvaluateRequest{ThreadID: 1, Statement: expr}},
	}
	// The plain path is sent too, with the plain condition, for servers that
	// convert strings themselves.
	want := [][]string{{latin1(path), latin1(expr), path, expr}, {latin1(expr)}}
	for i, req := range reqs {
		b, err := bazeldebug.MarshalDebugRequest(req)
		if err != nil {
			t.Fatal(err)
		}
		// In order: each path is followed by its own condition.
		rest := b
		for _, s := range want[i] {
			_, after, found := bytes.Cut(rest, []byte(s))
			if !found {
				t.Fatalf("request %d does not carry %q in order: %q", i, s, b)
			}
			rest = after
		}
	}
}

func TestEventStringsUseBazelEncoding(t *testing.T) {
	for _, tc := range []struct{ wire, want string }{
		{latin1("/tmp/ws/josé/defs.bzl"), "/tmp/ws/josé/defs.bzl"},
		{latin1("日本 😀"), "日本 😀"},
		{"plain", "plain"},
		// Text that is not Bazel's byte form is left alone.
		{"café", "café"},
		{"日本", "日本"},
		{"Ã© and 日", "Ã© and 日"},
	} {
		var msg []byte
		msg = protowire.AppendTag(msg, 1, protowire.BytesType)
		msg = protowire.AppendString(msg, tc.wire)
		var ev []byte
		ev = protowire.AppendTag(ev, bazeldebug.FieldError, protowire.BytesType)
		ev = protowire.AppendBytes(ev, msg)
		got, err := bazeldebug.UnmarshalDebugEvent(ev)
		if err != nil {
			t.Fatal(err)
		}
		if got.Error.Message != tc.want {
			t.Errorf("wire %q decoded as %q, want %q", tc.wire, got.Error.Message, tc.want)
		}
	}
}

func TestPausedLocationUsesBazelEncoding(t *testing.T) {
	const path = "/tmp/ws/josé/defs.bzl"
	field := func(num protowire.Number, data []byte) []byte {
		return protowire.AppendBytes(protowire.AppendTag(nil, num, protowire.BytesType), data)
	}
	location := field(1, []byte(latin1(path)))
	paused := field(1, field(4, location))
	got, err := bazeldebug.UnmarshalDebugEvent(field(bazeldebug.FieldThreadPaused, paused))
	if err != nil {
		t.Fatal(err)
	}
	if p := got.ThreadPaused.Thread.Location.Path; p != path {
		t.Errorf("paused at %q, want %q", p, path)
	}
}
