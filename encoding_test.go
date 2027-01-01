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
	want := [][]string{{path, expr}, {expr}}
	for i, req := range reqs {
		b, err := bazeldebug.MarshalDebugRequest(req)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range want[i] {
			if !bytes.Contains(b, []byte(latin1(s))) {
				t.Errorf("request %d does not carry %q in Bazel's encoding: %q", i, s, b)
			}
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
