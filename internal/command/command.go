package command

import (
	"github.com/spf13/cobra"
)

func New() *cds {
	root := &cds{}
	_ = root.command()
	buildCommand(root)
	return root
}

type baseCmd interface {
	command() *cobra.Command
	subCommands() []baseCmd
}

type defaultCmd struct {
	cmd     *cobra.Command
	subCmds []baseCmd
}

func buildCommand(bc baseCmd) {
	for _, sub := range bc.subCommands() {
		bc.command().AddCommand(sub.command())
		buildCommand(sub)
	}
	makeGroupRunnable(bc.command())
}

// makeGroupRunnable gives a group command (subcommands, no Run) a RunE that
// shows its help. Cobra shows a non-runnable command's help with no error, so
// an unknown subcommand (a typo) exited 0; a runnable one runs Args first, and
// cobra.NoArgs rejects it with `unknown command "x" for "cds ..."` (CDS-115).
func makeGroupRunnable(c *cobra.Command) {
	if !c.HasSubCommands() || c.Runnable() {
		return
	}
	if c.Args == nil {
		c.Args = cobra.NoArgs
	}
	c.RunE = func(cmd *cobra.Command, _ []string) error {
		return cmd.Help()
	}
}
