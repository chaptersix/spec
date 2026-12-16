// Command verify accepts one bare ScheduleSpec JSON document on stdin and
// emits its exact bytes only after successful verification.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	scheduler "github.com/chaptersix/spec"
	"io"
	"os"
	"time"
)

func run() error {
	after := flag.String("after", "", "require a matching nominal occurrence after this RFC3339 instant")
	portable := flag.Bool("portable", false, "use portable native timezone rules")
	flag.Parse()
	if flag.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flag.Arg(0))
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	d, err := (scheduler.CompileOptions{PortableZones: *portable}).CompileJSON(string(data))
	if err != nil {
		return err
	}
	if *after != "" {
		t, err := time.Parse(time.RFC3339Nano, *after)
		if err != nil {
			return err
		}
		if _, err = d.VerifyAfter("", t); err != nil {
			return err
		}
	}
	_, err = fmt.Fprint(os.Stdout, d.Source())
	return err
}
func main() {
	if err := run(); err != nil {
		_ = json.NewEncoder(os.Stderr).Encode(map[string]string{"code": scheduler.ErrorCode(err), "error": err.Error()})
		os.Exit(1)
	}
}
