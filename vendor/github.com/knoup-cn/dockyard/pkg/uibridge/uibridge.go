// Package uibridge 提供插件 UI 页面使用的宿主机桥接脚本（postMessage 协议）。
package uibridge

import (
	"embed"
	"io"
	"io/fs"
	"time"
)

// ScriptName 是挂在插件 UI 资源根目录下的桥接脚本文件名。
const ScriptName = "dockyard-bridge.js"

//go:embed bridge.js
var bridgeFS embed.FS

// WithBridge 返回一个叠加文件系统：在 base 的基础上额外提供 dockyard-bridge.js。
func WithBridge(base fs.FS) fs.FS {
	if base == nil {
		return nil
	}
	return &overlayFS{base: base}
}

type overlayFS struct {
	base fs.FS
}

func (o *overlayFS) Open(name string) (fs.File, error) {
	if name == ScriptName {
		data, err := bridgeFS.ReadFile("bridge.js")
		if err != nil {
			return nil, err
		}
		return &memFile{name: name, data: data}, nil
	}
	return o.base.Open(name)
}

type memFile struct {
	name string
	data []byte
	off  int64
}

func (f *memFile) Stat() (fs.FileInfo, error) {
	return memFileInfo{name: f.name, size: int64(len(f.data))}, nil
}

func (f *memFile) Read(p []byte) (int, error) {
	if f.off >= int64(len(f.data)) {
		return 0, io.EOF
	}
	n := copy(p, f.data[f.off:])
	f.off += int64(n)
	return n, nil
}

func (f *memFile) Close() error { return nil }

type memFileInfo struct {
	name string
	size int64
}

func (fi memFileInfo) Name() string       { return fi.name }
func (fi memFileInfo) Size() int64        { return fi.size }
func (fi memFileInfo) Mode() fs.FileMode  { return 0o444 }
func (fi memFileInfo) ModTime() time.Time { return time.Time{} }
func (fi memFileInfo) IsDir() bool        { return false }
func (fi memFileInfo) Sys() any           { return nil }

var (
	_ fs.FS     = (*overlayFS)(nil)
	_ io.Reader = (*memFile)(nil)
)
