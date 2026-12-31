package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"strings"
	"testing"

	"github.com/knoup-cn/dockyard/pkg/plugin"
	"github.com/knoup-cn/dockyard/pkg/uibridge"
)

func TestGreet(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{raw: `{}`, want: "Hello, world!"},
		{raw: `{"name":"Dockyard"}`, want: "Hello, Dockyard!"},
		{raw: `{"name":"  "}`, want: "Hello, world!"},
	}
	for _, tc := range cases {
		res, err := greet(context.Background(), json.RawMessage(tc.raw))
		if err != nil {
			t.Fatalf("greet(%s): %v", tc.raw, err)
		}
		if got := res.(greetResult).Message; got != tc.want {
			t.Errorf("greet(%s) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	_, err := greet(context.Background(), json.RawMessage(`[]`))
	var rpcErr *plugin.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != plugin.ErrCodeInvalidParams {
		t.Fatalf("greet array = %v, want invalid params", err)
	}
}

func TestEcho(t *testing.T) {
	res, err := echo(context.Background(), json.RawMessage(`{"message":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	got := res.(map[string]any)["echo"].(json.RawMessage)
	if string(got) != `{"message":"hi"}` {
		t.Fatalf("echo = %s", got)
	}
	res, err = echo(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.(map[string]any)["echo"].(json.RawMessage); string(got) != "null" {
		t.Fatalf("empty echo = %s", got)
	}
}

func TestUIResources(t *testing.T) {
	serverInR, serverInW := io.Pipe()
	serverOutR, serverOutW := io.Pipe()
	srv := plugin.NewServer(serverInR, serverOutW)
	ui, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.AttachUI(uibridge.WithBridge(ui)); err != nil {
		t.Fatal(err)
	}
	client := plugin.NewClient(serverOutR, serverInW)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ctx)
	}()
	defer func() {
		cancel()
		_ = client.Close()
		<-done
	}()

	var info plugin.UIInfo
	if err := client.Call(ctx, plugin.MethodUIInfo, nil, &info); err != nil {
		t.Fatal(err)
	}
	if info.Protocol != plugin.UIProtocolVersion || info.Entry != "index.html" {
		t.Fatalf("ui.info = %+v", info)
	}
	var asset plugin.UIReadResult
	if err := client.Call(ctx, plugin.MethodUIRead, map[string]string{"path": "index.html"}, &asset); err != nil {
		t.Fatal(err)
	}
	data, err := base64.StdEncoding.DecodeString(asset.ContentBase64)
	if err != nil || asset.Size != len(data) || !strings.Contains(string(data), "dockyard-bridge.js") {
		t.Fatalf("unexpected index asset: size=%d err=%v", asset.Size, err)
	}
	var missing plugin.UIReadResult
	err = client.Call(ctx, plugin.MethodUIRead, map[string]string{"path": "../plugin.json"}, &missing)
	if !plugin.IsUINotFound(err) {
		t.Fatalf("traversal error = %v, want UI not found", err)
	}
}
