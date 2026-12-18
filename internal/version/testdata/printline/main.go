// Command printline prints the release line of its build. The gueyp line test
// builds it with -ldflags stamping Line=main to show that the gueyp branch's
// code stays on the gueyp line.
package main

import (
	"fmt"

	"github.com/elvisgastelum/agent-config/internal/version"
)

func main() {
	fmt.Println(version.ReleaseLine())
}
