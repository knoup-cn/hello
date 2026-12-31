// Command dockyard-plugin-hello 是 Dockyard 的最小示例应用。
package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/knoup-cn/dockyard/pkg/plugin"
	"github.com/knoup-cn/dockyard/pkg/uibridge"
)

//go:embed ui
var uiFiles embed.FS

type greetParams struct {
	Name string `json:"name"`
}

type greetResult struct {
	Message string `json:"message"`
}

func main() {
	srv := plugin.NewServer(os.Stdin, os.Stdout)
	srv.Handle("hello.greet", greet)
	srv.Handle("hello.echo", echo)

	ui, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		fmt.Fprintln(os.Stderr, "dockyard-plugin-hello: prepare ui:", err)
		os.Exit(1)
	}
	endpoint, err := srv.AttachUI(uibridge.WithBridge(ui))
	if err != nil {
		fmt.Fprintln(os.Stderr, "dockyard-plugin-hello: attach ui:", err)
		os.Exit(1)
	}
	defer endpoint.Close()

	if err := srv.Serve(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "dockyard-plugin-hello:", err)
		os.Exit(1)
	}
}

func greet(_ context.Context, raw json.RawMessage) (any, error) {
	var p greetParams
	if trimmed := strings.TrimSpace(string(raw)); trimmed != "" && trimmed != "null" {
		if err := plugin.DecodeParams(raw, &p); err != nil {
			return nil, err
		}
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = "world"
	}
	return greetResult{Message: "Hello, " + name + "!"}, nil
}

func echo(_ context.Context, raw json.RawMessage) (any, error) {
	if len(raw) == 0 {
		raw = json.RawMessage("null")
	}
	return map[string]any{"echo": raw}, nil
}
