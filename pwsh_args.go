package main

// pwsh_args.go — pwsh 参数解析 / -EncodedCommand 编解码（纯逻辑，跨平台可测）。

import (
	"encoding/base64"
	"strings"
)

// parsePwshArgs 解析 -Command/-File/-EncodedCommand，其余参数原样保留（keep）。
func parsePwshArgs(args []string) (cmd, file, enc string, keep []string) {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-Command", "/Command":
			if i+1 < len(args) {
				cmd = args[i+1]
				i++
			}
		case "-File", "/File":
			if i+1 < len(args) {
				file = args[i+1]
				i++
			}
		case "-EncodedCommand", "/EncodedCommand":
			if i+1 < len(args) {
				enc = args[i+1]
				i++
			}
		default:
			keep = append(keep, args[i])
		}
	}
	return
}

// decodeBase64 解 UTF-16LE 编码命令（PowerShell -EncodedCommand 格式）。
func decodeBase64(s string) string {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return ""
	}
	var sb strings.Builder
	for i := 0; i+1 < len(b); i += 2 {
		sb.WriteRune(rune(uint16(b[i]) | uint16(b[i+1])<<8))
	}
	return sb.String()
}

// encodeBase64 编码为 UTF-16LE（PowerShell -EncodedCommand 格式）。
func encodeBase64(s string) string {
	var b []byte
	for _, r := range s {
		b = append(b, byte(r), byte(r>>8))
	}
	return base64.StdEncoding.EncodeToString(b)
}
