package plugin

import (
	"bytes"
	"encoding/json"
)

// DecodeParams 将 JSON 对象参数解码到 dst。空参数、null、数组、标量或非法 JSON
// 都返回 -32602 参数错误。
func DecodeParams(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] != '{' {
		return InvalidParamsf("参数必须为对象")
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return InvalidParamsf("参数格式错误: %v", err)
	}
	return nil
}
