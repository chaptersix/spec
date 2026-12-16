//go:build js && wasm

// Browser worker entry point. Each request has an independent compilation.
package main

import (
	"encoding/json"
	scheduler "github.com/chaptersix/spec"
	"github.com/chaptersix/spec/internal/preview"
	"syscall/js"
)

func main() {
	js.Global().Set("previewSchedule", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) != 1 || args[0].Type() != js.TypeString {
			return `{"code":"invalid_request","error":"expected one JSON string"}`
		}
		out, err := preview.Run(args[0].String(), scheduler.CompileOptions{})
		if err != nil {
			out = map[string]string{"code": scheduler.ErrorCode(err), "error": err.Error()}
		}
		data, _ := json.Marshal(out)
		return string(data)
	}))
	select {}
}
