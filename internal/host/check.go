// Package host checks Tank's Linux prerequisites and plans host setup.
package host

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const DefaultDir = "/var/lib/tank"

// access(2) mode bits.
const (
	read   = 4
	write  = 2
	search = 1
)

const uri = "qemu:///system"

// Scope keeps VM-only checks out of image builds.
type Scope int

const (
	Build Scope = iota
	Full
)

type Check struct {
	Name   string
	Passed bool
	Hint   string
}

type Report struct {
	Checks         []Check
	Actions        []Action
	pendingLibvirt bool
}

func (r *Report) check(name string, ok bool, hint string) {
	if ok {
		hint = ""
	}
	r.Checks = append(r.Checks, Check{Name: name, Passed: ok, Hint: hint})
}

func (r Report) Ready() bool {
	for _, c := range r.Checks {
		if !c.Passed {
			return false
		}
	}
	return true
}

func hasTool(name string) bool {
	_, err := exec.LookPath(name)
	// Daemon helpers can live outside the login PATH.
	if err != nil && (name == "libvirtd" || name == "virtqemud" || name == "dnsmasq") {
		_, err = exec.LookPath("/usr/sbin/" + name)
	}
	return err == nil
}

// Inspect never invokes sudo. Only check VM prerequisites for doctor and setup.
func Inspect(ctx context.Context, dir string, scope Scope) Report {
	var r Report
	p := localPlatform()
	r.tools(p, hasTool, scope)
	r.groups(scope)
	r.storage(dir)
	if scope == Full {
		r.check("/dev/kvm access", syscall.Access("/dev/kvm", read|write) == nil, "Enable hardware virtualization, load the KVM module and check device permissions")
	}
	connected := false
	if hasTool("virsh") {
		_, err := query(ctx, "virsh", "-c", uri, "version")
		connected = err == nil
		r.check("libvirt system connection", connected, "Check the libvirt service and access with virsh -c "+uri+" version")
	}
	if scope == Full {
		r.network(ctx, p, connected)
		r.appliance(ctx, dir)
		if len(p.install) == 0 && !r.Ready() {
			r.Actions = nil
			r.check("Automatic setup", false, "Install prerequisites manually on this distribution")
		}
	}
	return r
}

func (r *Report) groups(scope Scope) {
	u, err := user.Current()
	if err != nil {
		r.check("Current user", false, err.Error())
		return
	}
	assigned, err := u.GroupIds()
	if err != nil {
		r.check("User groups", false, err.Error())
		return
	}
	active, err := os.Getgroups()
	if err != nil {
		r.check("Session groups", false, err.Error())
		return
	}
	for _, name := range []string{"libvirt", "kvm"} {
		if scope == Build && name == "kvm" {
			continue
		}
		g, err := user.LookupGroup(name)
		member, live := false, false
		if err == nil {
			member = slices.Contains(assigned, g.Gid)
			live = slices.ContainsFunc(active, func(id int) bool { return strconv.Itoa(id) == g.Gid }) || g.Gid == u.Gid
		} else if _, missing := err.(user.UnknownGroupError); !missing {
			r.check(name+" group", false, err.Error())
			continue
		}
		r.membership(u.Username, name, member, live)
	}
}

func (r *Report) membership(username, name string, member, live bool) {
	hint := "Add " + username + " to the " + name + " group and log back in"
	if member && !live {
		hint = "Log out and back in to activate group membership"
		if name == "libvirt" {
			r.pendingLibvirt = true
		}
	} else if !member && username != "root" {
		r.add("usermod", "-aG", name, "--", username)
	}
	r.check(name+" group", member && live, hint)
}

func (r *Report) storage(dir string) {
	// Never apply privileged changes to user-supplied paths or symlinks.
	stat := os.Stat
	if dir == DefaultDir {
		stat = os.Lstat
	}
	info, err := stat(dir)
	writable := err == nil && info.IsDir() && syscall.Access(dir, write|search) == nil
	hint := "Provide a writable, searchable directory"
	if r.pendingLibvirt && dir == DefaultDir {
		hint = "Log out and back in, then check storage again"
	}
	if dir == DefaultDir && (os.IsNotExist(err) || err == nil && info.IsDir() && !writable && !r.pendingLibvirt) {
		r.add("install", "-d", "-o", "root", "-g", "libvirt", "-m", "2775", DefaultDir)
		hint = "Create /var/lib/tank with owner root:libvirt and mode 2775"
	}
	r.check("Storage "+dir, writable, hint)
}

func query(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}
