// Command release fetches a plan repo as a release build of agi would. A test builds it and shows that it
// refuses the file remote that the tests of planrepo reach.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

func main() {
	clone, err := planrepo.Find(os.Args[1], os.Args[2])
	if err == nil {
		_, err = clone.Fetch(context.Background())
	}
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Println("fetched")
}
