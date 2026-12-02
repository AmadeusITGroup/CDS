package command

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUnknownCommandFails: an unknown command or subcommand (a typo) is an
// error naming it, not the help with exit 0 (CDS-115). A group alone still
// shows its help.
func TestUnknownCommandFails(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"nosuchcmd"}, `unknown command "nosuchcmd" for "cds"`},
		{[]string{"projet", "run", "q155"}, `unknown command "projet" for "cds"`},
		{[]string{"project", "nosuch"}, `unknown command "nosuch" for "cds project"`},
		{[]string{"space", "nosuch"}, `unknown command "nosuch" for "cds space"`},
		{[]string{"space", "orc", "nosuch"}, `unknown command "nosuch" for "cds space orc"`},
	}
	for _, tc := range cases {
		root := New()
		var out bytes.Buffer
		root.cmd.SetOut(&out)
		root.cmd.SetErr(&out)
		root.cmd.SetArgs(tc.args)
		err := root.Execute()
		require.Error(t, err, "%v", tc.args)
		assert.Contains(t, err.Error(), tc.want)
	}

	for _, args := range [][]string{{}, {"project"}, {"space", "orc"}} {
		root := New()
		var out bytes.Buffer
		root.cmd.SetOut(&out)
		root.cmd.SetArgs(args)
		require.NoError(t, root.Execute(), "%v", args)
		assert.Contains(t, out.String(), "Available Commands", "%v", args)
	}
}
