// Command printline prints the release line of its build.
// TestBuildReportsStampedLine builds it with and without -ldflags stamping
// Line.
package main

import (
	"fmt"

	"github.com/elvisgastelum/agent-config/internal/version"
)

func main() {
	fmt.Println(version.ReleaseLine())
}
