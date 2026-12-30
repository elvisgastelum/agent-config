package hookrun

import (
	"github.com/elvisgastelum/agent-config/internal/hooks/prdguard"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

func init() {
	Register(prdguard.Name, func(r Request) int {
		return prdguard.Run(r.Stdin, r.Stdout, prdguard.Host{
			Environ: paths.FromOS().Environ,
			Getwd:   r.Getwd,
			DataDir: func() string { return paths.FromOS().DataDir() },
		})
	})
}
