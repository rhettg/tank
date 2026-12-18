# Tank

**Deterministic VM images. Disposable machines. Built for libvirt.**

Tank is an opinionated, Unix-style tool for **building and running virtual machines locally** using **libvirt and KVM**.

If you want VMs that feel as cheap and repeatable as containers—but remain real machines—Tank is for you.

---

## What Tank does

Tank has two responsibilities:

1. **Build immutable VM images** from files and shell scripts
2. **Run disposable virtual machines** from those images using libvirt

---

## Prepare the host

Run these commands as the user who will run Tank. They work outside a project,
including after a mise or tarball install. Use `./tank` for a local source build.

```bash
tank doctor         # Check the host without sudo
tank setup          # Preview changes
tank setup --apply  # Run the proposed changes with sudo and check again
```

`doctor` checks the build tools, KVM device access, group membership in the
current session, storage access, the system libvirt connection and the default
network. It exits nonzero if any check fails. It doesn't build an image or boot a VM.

On Arch (including Omarchy), Debian, Ubuntu and Fedora, setup can install missing
packages, add your account to the libvirt and kvm groups, configure
`/var/lib/tank`, enable libvirt with systemd, and start the existing default
network with autostart. On hosts with restricted kernel access, setup can also
build a fixed guestfs appliance. Review the plan before applying it. Membership in
`libvirt` grants management access to system VMs. Package managers may prompt
for confirmation. Setup stops at the first failed command. Rerun it to see
what remains.

**Log out and back in after group changes**, then run `tank doctor` again.
The verification after `--apply` exits nonzero while checks still fail, including
when the current session has stale groups.

Setup leaves firewall rules, hardware virtualization settings, custom
`TANK_CACHE_DIR` paths and missing network definitions to you. See the
[prerequisites](#prerequisites) for manual setup and networking guidance.

## Create your first project

Run `tank init` in a terminal to open guided setup:

1. Choose Ubuntu 24.04 LTS, Ubuntu 22.04 LTS, or a custom image URL/local path.
2. Pick bundled layers: SSH access (selected by default), dotfiles, Tailscale,
   console login, and preboot diagnostics. The picker explains each layer and
   its setup requirements.
3. Move to **Done — review project** and press Enter, then review your choices
   and press Enter to create the project.

Use arrow keys to navigate, Space or Enter to toggle layers, Escape to go back, and
Ctrl+C to cancel. Files are created only after the review step. Existing project
files are never overwritten.

Ubuntu choices use the host architecture (`amd64` or `arm64`) and publisher
release URLs, which can change over time. Use a dated image URL or a managed local
image when you need a fixed base. Initialization does not download or boot an image.

If you select dotfiles or Tailscale, copy the generated `.env.example` to `.env`
and fill in the values. Then run `tank start` followed by `tank ssh`.
The optional console layer creates a sudo-enabled `tank` account with password
`tank`; the picker shows this before you select it.

For scripts or a known image, the explicit form skips the wizard and creates the
starter project with SSH access:

```bash
tank init https://cloud-images.ubuntu.com/releases/24.04/release/ubuntu-24.04-server-cloudimg-amd64.img
```

## Personal bases and layers

Run `tank config init` to create the personal catalog directories and commented
examples. Existing files are preserved, so it is safe to run again. Rename
`bases/.example` to `bases/ubuntu-dev` or `layers/.example` to `layers/60-devtools`,
then edit them. Hidden examples stay out of the picker until renamed.

Tank merges its installed catalog with `$XDG_CONFIG_HOME/tank/` (normally
`~/.config/tank/`). Personal entries override installed entries with the same
name. The init picker labels entries as `user` or `Tank`. You do not need to copy
all the shipped entries or modify system files.

```text
~/.config/tank/
├── bases/
│   └── ubuntu-dev
└── layers/
    └── 60-devtools/
        ├── DESCRIPTION
        ├── install
        └── files/
```

A base catalog file uses its filename as its name, its first comment as an
optional description, and exactly one non-comment line as the image URL or path:

```text
# Ubuntu development baseline
https://example.com/my-dev-image.qcow2
```

Blank lines and additional comments are ignored. Relative image paths resolve
against the catalog file's directory. `{arch}` in a URL/path expands to the host
architecture (`amd64` or `arm64`). Initialization writes only the resolved URL or
path into the project's `BASE`; project `BASE` parsing is unchanged. Shipped bases
use the same format under `share/bases/`.

Layers use normal Tank layer directories, including `install`, `firstboot`,
`preboot`, `files/`, and `volumes/`. Optional plain-text metadata files provide
picker help: `DESCRIPTION` explains the layer, `SETUP` explains required setup,
and `.env.example` contributes configuration placeholders to the generated
project's `.env.example`. Credentials should stay in your project's `.env`.

A numeric prefix controls layer order and is excluded from its override name:
`60-dotfiles` overrides shipped `00-dotfiles`. Without a numeric prefix, a personal
layer such as `devtools` is added as `50-devtools`. The `10-base` directory is
reserved for the generated project provisioning script. Only `user-ssh` is
selected by default. Duplicate layer names within one catalog are errors.

Projects symlink directly to the selected layer directories, so subsequent edits
to those directories affect future builds. Run `tank layers --available` from any directory to browse the same merged catalog
as the picker; add `--json` for descriptions, setup requirements, and source paths.
Catalog discovery creates no user configuration files. `TANK_SHARE_DIR` continues to override the installed catalog
location; personal entries are merged on top.

## Command reference

* **`tank doctor`** — Check host readiness and show fixes
* **`tank setup [--apply]`** — Preview host changes or apply them with sudo

* **`tank config init`** — Create personal catalog directories and examples without overwriting files
* **`tank init [base-url]`** — Interactively choose a base image and bundled layers, or pass an image URL/path for non-interactive setup
* **`tank start [name] [--no-cache]`** — Build image (if needed) and start the VM (skip cached build stages)
* **`tank stop [name]`** — Stop the VM
* **`tank destroy [name]`** — Stop and remove the VM completely
* **`tank ssh [name]`** — Connect to the VM over SSH
* **`tank status [name] [--json]`** — Show project status: instance state, IP, build cache, image freshness, layers, and volumes
* **`tank list [--json]`** — List all instances with status and IP (`tank ls` and `tank ps` are aliases)
* **`tank build [--no-cache]`** — Build the VM image without starting (skip cached build stages)
* **`tank prune [--apply] [--explain <hash>]`** — Show or remove unreachable cached build artifacts
* **`tank pin <hash>`** — Keep a cached build even if nothing currently uses it
* **`tank unpin <hash>`** — Remove a build pin
* **`tank layers [--available] [--json]`** — List project layers with content hashes, or browse the merged user/shipped catalog
* **`tank volume list [--instance <name> | --all] [--json]`** — List persistent volumes (`tank volume ls` is an alias)
* **`tank volume rm <name>`** — Remove a persistent volume

`--json` output is currently experimental. The available fields and schema may change between releases.

Run multiple instances from the same image:

```bash
tank start                     # uses directory name, e.g. "myproject"
tank start secondary --cpus 4  # custom name "secondary"
tank start dev --memory 8192   # custom name "dev"
```

Optional arguments to `tank start`:

* `--cpus N` — CPU count (default: 2)
* `--memory MB` — RAM in MB (default: 4096)
* `--disk SIZE` — Disk size (default: 40G)

## The filesystem *is* the interface

Tank projects are driven entirely by the filesystem.

A minimal project:

```
myproject/
├── BASE
├── layers/
│   ├── 10-common/
│   ├── 20-devtools/
│   └── 90-project/
└── cloud-init.yaml
```

---

## Base images (explicit and pinned)

Every image has a **BASE** layer.

The `BASE` file can be:

* a qcow2 file (or symlink)
* a text file containing a remote URL (`https://cloud-images.ubuntu.com/releases/24.04/release/ubuntu-24.04-server-cloudimg-amd64.img`)`

Bases are:

* downloaded or imported once
* cached locally
* immutable

---

## Layers: composable, ordered, filesystem-driven

Layers are directories under `layers/`.

Each layer may contain:

* `preboot` — executed on the host before instance creation (can edit cloud-init)
* `install` — executed during image build (executes directly if it has a shebang; otherwise defaults to `/bin/sh`)
* `firstboot` — executed on first VM boot (executable)
* `files/` — filesystem overlay copied verbatim
* `volumes/` — persistent storage and network mount declarations

Example:

```
layers/
├── 10-common/
│   ├── install
│   └── files/
│       └── etc/
│           └── motd
├── 20-devtools/
│   ├── install
│   └── files/
│       └── usr/
│           └── local/
│               └── bin/
└── 90-project/
    └── install
```

### Composition rules

* Layers are applied **in lexicographic order**
* Later layers override earlier files
* Scripts execute in the same order
* Everything is deterministic

There is no hidden merge logic—just filesystem semantics.

## Prerequisites

Tank requires **libvirt**, **QEMU/KVM**, and uses `qemu:///system` for VM management.

### System packages

* `libvirt` (provides `virsh`)
* `qemu-full` (or equivalent, provides `qemu-img`)
* `guestfs-tools` (provides `virt-customize` for applying layers)
* `virt-install` (deb: `virtinst`, rpm: `virt-install`)
* `genisoimage` (or `mkisofs`/`xorriso` for cloud-init ISOs)

On Arch and Omarchy, install `lvm2`, `dhcpcd` and `gptfdisk` before building
the appliance. Tank uses `sgdisk` from `gptfdisk` to grow GPT disks.
`tank setup --apply` installs missing packages.

### Guestfs appliance cache

Tank relies on `virt-customize` (libguestfs). On some distros (notably Ubuntu),
libguestfs cannot build its supermin appliance without a readable host kernel.
Tank looks for an appliance in the following order.

* Cached appliance in `/var/lib/tank/guestfs/`
* System appliance (for example, `/usr/lib/libguestfs/appliance`)
* Appliance specified by `LIBGUESTFS_PATH`
* Appliance built by setup under `/var/cache/tank/`
* Local build with `libguestfs-make-fixed-appliance` when a kernel is readable
* Download a prebuilt appliance from `download.libguestfs.org`

If the kernel is unreadable and no usable appliance exists, `tank setup --apply`
runs `libguestfs-make-fixed-appliance` with sudo. The resulting kernel copy,
initrd and root image are readable by the libvirt group. The original kernel
permissions stay unchanged. The cache is separate from the group-writable
image store.

### Build defaults

Tank defaults to a larger build appliance memory size and root disk size to
avoid surprises during heavy installs:

* `TANK_BUILD_MEM_MB` sets the libguestfs appliance memory used by
  `virt-customize` (defaults to 8192). This is applied via
  `LIBGUESTFS_MEMSIZE` when not already set.
* `TANK_BUILD_ROOT_SIZE` sets the fallback root disk size for builds (defaults
  to 50G). Layer `volumes/root` declarations still take precedence.

### Groups

Your user must be in the `libvirt` and `kvm` groups:

```bash
sudo usermod -aG libvirt,kvm $USER
```

Log out and back in for the groups to take effect.

The `libvirt` group grants access to `virsh` and the system connection. The `kvm`
group grants access to `/dev/kvm` for hardware-accelerated virtualization — without
it, QEMU falls back to software emulation (TCG), which is dramatically slower.

### Storage directory

Tank stores images and instances in `/var/lib/tank`. Create it with:

```bash
sudo mkdir -p /var/lib/tank
sudo chown root:libvirt /var/lib/tank
sudo chmod 2775 /var/lib/tank
```

This gives:

* `root` ownership (conventional for `/var/lib`)
* `libvirt` group with write access (so any `libvirt` group member can run `tank`)
* Setgid bit so new files/directories inherit the `libvirt` group
* `libvirt-qemu` (the user QEMU runs as under system mode) can read images via world-readable permissions

### Networking + firewall

Tank uses libvirt's default network (`virbr0`) for DHCP, DNS, and NAT. If your host
firewall blocks DHCP or routed traffic, VMs will boot but never get an IP address.

The Debian/RPM packages apply the following on install:

* ensure libvirt's `default` network is started and autostarted
* add a UFW profile allowing DHCP/DNS on `virbr0`
* add a routed UFW rule so guests can reach the outside world

If you use UFW manually, the equivalent commands are:

```bash
sudo ufw app update Tank
sudo ufw allow in on virbr0 to any app Tank
sudo ufw route allow in on virbr0 out on <uplink>
```

Replace `<uplink>` with your host's outbound interface (e.g., `eth0` or `wlan0`).

---

## Storage model (qcow2 backing chains)

Tank stores everything under `/var/lib/tank/`.

```
/var/lib/tank/
├── images/
│   └── <base-image-name>.img
├── builds/
│   └── <project-hash>.qcow2
└── instances/
    └── <instance-name>/
        ├── disk.qcow2
        └── cloud-init.iso
```

### Instance disks

Each instance gets a copy-on-write overlay:

```
builds/<project-hash>.qcow2  (immutable, shared)
  ↑
instances/<name>/disk.qcow2  (mutable, per-instance)
```

This allows:

* multiple instances from the same build
* fast instance creation
* changes isolated per instance

### Automatic cache cleanup

Tank automatically prunes **unreachable, unpinned cached builds** after a
successful `tank build` or `tank start`.

Tank keeps cached build artifacts that are still reachable from:

* the latest recorded build for an existing project
* any instance disk still backed by that build chain
* any build you explicitly pinned with `tank pin <hash>`

Anything else in `builds/` is eligible for removal.

You can inspect or manage this directly:

* `tank status` shows whether reclaimable build cache exists
* `tank prune` shows what would be reclaimed
* `tank prune --apply` removes unreachable cached builds immediately
* `tank prune --explain <hash>` explains why a build is kept or reclaimable
* `tank pin <hash>` / `tank unpin <hash>` override automatic cleanup

See [docs/GC.md](docs/GC.md) for the full garbage-collection model.

---

## Volumes: persistent storage that survives rebuilds

Layers can declare **persistent volumes** that are created, formatted, and mounted
automatically. Destroy a VM, rebuild it, start it again — your data is still there.

`tank prune` and automatic build pruning do **not** delete persistent volumes.

### Layer volumes

Add a `volumes/` directory to any layer. Each file declares one volume:

```
layers/50-postgres/
├── install
├── firstboot
└── volumes/
    └── pgdata
```

**`layers/50-postgres/volumes/pgdata`:**
```
mount: /var/lib/postgresql
size: 20G
```

That's it. Tank will:

* create the qcow2 volume if it doesn't exist
* attach it to the VM
* format and mount it before your `firstboot` script runs

The postgres layer can be **symlinked into any project** and it brings its
storage requirement with it.

### Root disk sizing

Any layer can declare a root disk size requirement:

```
layers/50-big-models/
└── volumes/
    └── root
```

**`layers/50-big-models/volumes/root`:**
```
size: 200G
```

When multiple layers declare root sizes, Tank uses the largest value. A
machine-learning layer that needs 200G just says so — any project that
includes it gets the right disk size.

During builds, Tank also grows the root filesystem inside the resized image
using libguestfs. This keeps `virt-customize` from running out of space when
install scripts expect the larger disk. If the filesystem type is unsupported
or can't be detected, the resize step is skipped and the build may still fail.

By default, builds assume a 50G root disk even when no layer declares a root
volume. Override this default with `TANK_BUILD_ROOT_SIZE` or add a
`volumes/root` declaration in any layer.

### Network mounts

Network filesystems use the same `volumes/` directory:

```
layers/90-nfs/volumes/shared
  mount: /mnt/shared
  source: 192.168.1.10:/export/data
  type: nfs
  options: rw,soft
```

If the file has a `source:`, it's a network mount. If it has a `size:`, it's
a block volume.

### The rebuild experience

```
$ tank destroy
▸ Force stopping VM tank-myproject
▸ Removing instance files
✓ Instance myproject destroyed
  Persistent volumes retained: pgdata (20G)

$ tank start
▸ Creating overlay disk
▸ Reattaching volume pgdata (20G) → /var/lib/postgresql
▸ Starting VM tank-myproject
✓ Instance myproject started
```

### Volume management

```bash
tank volume list                  # volumes for instances in this project
tank volume list --instance myproject-secondary
tank volume list --all            # all volumes, including orphaned
tank volume rm myproject-pgdata   # delete a volume (with confirmation)
```

See [docs/VOLUMES.md](docs/VOLUMES.md) for the full volume reference.

---

## Optional: cloud-init

Cloud-init is supported **only for first-boot identity**:

* SSH keys
* hostnames
* per-instance users

Layers can also include a `preboot` host hook to edit the generated cloud-init
before the VM boots (for example, to inject short-lived secrets).

### Preboot hooks

The `preboot` script runs on the host before instance creation. It receives:

* `TANK_PROJECT_ROOT` — absolute path to project root
* `TANK_INSTANCE_NAME` — resolved instance name
* `TANK_LAYER_PATH` — absolute path to the current layer
* `TANK_CLOUD_INIT` — writable path to the cloud-init user-data file
* `TANK_WORK_DIR` — temporary directory for hook scratch files

Hooks run in layer order and can edit `TANK_CLOUD_INIT` in place. If a hook exits
non-zero, `tank start` aborts with an error.

Images remain reusable.
Instances remain unique.

---

## Integration tests

Run `go test ./...` for unit tests. The integration harness builds the checkout
and boots a disposable Linux host directly with QEMU. It installs packages and
configures libvirt inside that guest. The workstation only needs x86-64 Linux,
nested KVM, about 6 GiB of available RAM per test, several GiB of free disk,
internet access, Go, QEMU with user networking, `qemu-img`, `genisoimage`,
OpenSSH, curl, tar and GNU coreutils. Run as a regular user with access to
`/dev/kvm`.

```bash
scripts/integration/host.sh                            # Ubuntu 24.04 setup
scripts/integration/host.sh --distro arch --lifecycle  # One complete run
scripts/integration/host.sh --distro all --lifecycle   # Ubuntu, Arch, Fedora 44
```

`--distro` selects the system running Tank. Choose `ubuntu` (default), `arch`,
`fedora` or `all`. The last option runs the guests sequentially, continues after
a failure and returns a nonzero status if any test fails.

The setup test checks a clean host, previews and applies setup, reconnects to
activate group membership, repeats setup and verifies recovery from a stopped
libvirt network with autostart disabled.

`--lifecycle` also runs a small project from `tank init` through `tank destroy`.
Every host builds the same Ubuntu guest. A local HTTP server supplies the verified
base image, and the bundled SSH layer uses the network for its dependencies.
The test checks the running VM through SSH and public JSON output. It verifies
that SSH restarts a stopped VM, that an edited layer reaches the replacement
VM, and that only the persistent volume keeps its data after destruction.

Images are checked against publisher SHA-256 manifests when downloaded and
cached in `dist/vm-cache/`. Remove the corresponding `.img` file between runs
to refresh it. Each run discards its disk overlay and SSH keys on exit.

## Claude Code

Tank includes a [Claude Code](https://docs.anthropic.com/en/docs/claude-code) skill. Install it with:

```bash
npx skills add https://github.com/rhettg/tank
```

---

## Philosophy

> Machines are cheap.
> Images are intentional.
> Rebuild instead of repair.

Tank brings container-style ergonomics to virtual machines—without pretending VMs are containers.

---
