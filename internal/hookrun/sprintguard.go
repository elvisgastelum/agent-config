package hookrun

import (
	"github.com/elvisgastelum/agent-config/internal/hooks/sprintguard"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

func init() {
	Register(sprintguard.Name, func(r Request) int {
		return sprintguard.Run(r.Stdin, r.Stdout, sprintguard.Host{
			Environ: paths.FromOS().Environ,
			Getwd:   r.Getwd,
			DataDir: func() string { return paths.FromOS().DataDir() },
		})
	})
}
