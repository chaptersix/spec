// Command schedule accepts one preview request per line on stdin.
// It runs as a native executable or a WASI Preview 1 command.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	scheduler "github.com/chaptersix/spec"
	"os"

	"github.com/chaptersix/spec/internal/preview"
)

func main() {
	portable := flag.Bool("portable", false, "use portable native timezone rules")
	// WASI hosts may supply an empty argument vector, including no argv[0].
	if len(os.Args) > 0 {
		flag.Parse()
	}
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 8<<20)
	out := json.NewEncoder(os.Stdout)
	for in.Scan() {
		r, err := preview.Run(in.Text(), scheduler.CompileOptions{PortableZones: *portable})
		if err != nil {
			r = map[string]string{"error": err.Error(), "code": scheduler.ErrorCode(err)}
		}
		if err := out.Encode(r); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if err := in.Err(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
