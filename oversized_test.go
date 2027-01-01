package bazeldebug

import (
	"bufio"
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// childrenReply is a GetChildren reply with more values than one event may hold.
func childrenReply(seq int64) []byte {
	var children []byte
	for range maxEventMessages {
		children = appendBytesField(children, 1, nil)
	}
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(seq))
	return appendBytesField(b, FieldGetChildren, children)
}

// A reply that is too large fails its own request, not the session.
func TestOversizedReplyFailsOnlyItsCall(t *testing.T) {
	c, remote := testPipe(t, ClientCallbacks{})
	reader := bufio.NewReader(remote)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	call := func(req *DebugRequest) <-chan error {
		result := make(chan error, 1)
		go func() {
			_, err := c.Call(ctx, req)
			result <- err
		}()
		if _, err := ReadDelimitedFrame(reader); err != nil {
			t.Fatal(err)
		}
		return result
	}

	result := call(&DebugRequest{GetChildren: &GetChildrenRequest{ThreadID: 1, ValueID: 2}})
	if err := WriteDelimitedFrame(remote, childrenReply(1)); err != nil {
		t.Fatal(err)
	}
	err := <-result
	if !errors.Is(err, ErrTooManyMessages) || errors.Is(err, ErrMalformedMessage) {
		t.Fatalf("GetChildren error = %v, want ErrTooManyMessages only", err)
	}

	result = call(&DebugRequest{StartDebugging: &StartDebuggingRequest{}})
	sendWire(t, remote, "0802ca0600")
	if err := <-result; err != nil {
		t.Fatalf("call after an oversized reply: %v", err)
	}
}

// An oversized event answers no request, so its state change cannot be skipped.
func TestOversizedEventWithoutSequenceEndsSession(t *testing.T) {
	c, remote := testPipe(t, ClientCallbacks{})
	if err := WriteDelimitedFrame(remote, childrenReply(0)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("session left open")
	}
}

// A large reply that arrives late must not cut the release of workers short.
func TestOversizedReplyDuringDetach(t *testing.T) {
	c, remote := testPipe(t, ClientCallbacks{})
	reader := bufio.NewReader(remote)
	result := make(chan error, 1)
	go func() {
		_, err := c.Call(t.Context(), &DebugRequest{GetChildren: &GetChildrenRequest{ThreadID: 1, ValueID: 2}})
		result <- err
	}()
	if _, err := ReadDelimitedFrame(reader); err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	go func() { closed <- c.Close(time.Second) }()
	expectDetachRequest(t, reader, 2, 0xaa) // clear breakpoints
	expectDetachRequest(t, reader, 3, 0xb2) // resume
	if err := <-result; !errors.Is(err, ErrClientClosed) {
		t.Fatalf("pending call = %v, want ErrClientClosed", err)
	}

	if err := WriteDelimitedFrame(remote, childrenReply(1)); err != nil {
		t.Fatal(err)
	}
	// The client is still listening for the acknowledgements.
	sendWire(t, remote, "0802aa0600")
	sendWire(t, remote, "0803b20600")
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
}

// Only a read can be too large without leaving Bazel's state in doubt.
func TestOversizedReplyToMutationEndsSession(t *testing.T) {
	c, remote := testPipe(t, ClientCallbacks{})
	reader := bufio.NewReader(remote)
	result := make(chan error, 1)
	go func() {
		_, err := c.Call(t.Context(), &DebugRequest{SetBreakpoints: &SetBreakpointsRequest{}})
		result <- err
	}()
	if _, err := ReadDelimitedFrame(reader); err != nil {
		t.Fatal(err)
	}
	if err := WriteDelimitedFrame(remote, childrenReply(1)); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrTooManyMessages) {
		t.Fatalf("error = %v", err)
	}
	select {
	case <-c.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("session left open")
	}
}
