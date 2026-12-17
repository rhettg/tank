package host

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Action is a privileged command or a deferred check for the default network.
// Fresh installs cannot query the network until libvirt is running.
type Action struct {
	args    []string
	network bool
}

func (a Action) String() string {
	if a.network {
		return "Start the default libvirt network and enable autostart if needed"
	}
	return "sudo " + strings.Join(a.args, " ")
}

func (r *Report) add(args ...string) {
	r.Actions = append(r.Actions, Action{args: args})
}

func (r *Report) ensureNetwork() {
	r.Actions = append(r.Actions, Action{network: true})
}

func (r Report) Apply(ctx context.Context, in io.Reader, out, stderr io.Writer) error {
	if os.Geteuid() == 0 {
		return fmt.Errorf("run tank setup --apply as your regular user, Tank calls sudo when needed")
	}
	return r.apply(func(stdout io.Writer, args ...string) error {
		cmd := exec.CommandContext(ctx, "sudo", args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = in, stdout, stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("sudo %s: %w", strings.Join(args, " "), err)
		}
		return nil
	}, out)
}

type runner func(io.Writer, ...string) error

func (r Report) apply(run runner, out io.Writer) error {
	for _, action := range r.Actions {
		if action.network {
			if err := configureNetwork(run, out); err != nil {
				return err
			}
		} else if err := run(out, action.args...); err != nil {
			return err
		}
	}
	return nil
}

func configureNetwork(run runner, out io.Writer) error {
	var info strings.Builder
	if err := run(&info, "LC_ALL=C", "virsh", "-c", uri, "net-info", "default"); err != nil {
		return fmt.Errorf("check that the default libvirt network is defined: %w", err)
	}
	active, auto, valid := networkState(info.String())
	if !valid {
		return fmt.Errorf("cannot determine default network state from virsh net-info")
	}
	if !active {
		if err := run(out, "virsh", "-c", uri, "net-start", "default"); err != nil {
			return err
		}
	}
	if !auto {
		return run(out, "virsh", "-c", uri, "net-autostart", "default")
	}
	return nil
}
