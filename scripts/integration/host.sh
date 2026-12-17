#!/usr/bin/env bash
# Each invocation owns a fresh guest, including its disk and credentials.
set -euo pipefail
distro=ubuntu
lifecycle=false
while (( $# )); do
    case "$1" in
        --distro) distro=${2:?expected ubuntu, arch, fedora or all}; shift ;;
        --lifecycle) lifecycle=true ;;
        *) echo "Usage: $0 [--distro ubuntu|arch|fedora|all] [--lifecycle]" >&2; exit 2 ;;
    esac
    shift
done
case "$distro" in
    all)
        status=0
        for os in ubuntu arch fedora; do
            args=(--distro "$os")
            if $lifecycle; then args+=(--lifecycle); fi
            "$0" "${args[@]}" || { echo "FAIL: $os" >&2; status=1; }
        done
        exit "$status" ;;
    ubuntu|arch|fedora) ;;
    *) echo "Unknown distribution: $distro" >&2; exit 2 ;;
esac
cd "$(dirname "$0")/../.."
[[ $(uname -m) == x86_64 && -r /dev/kvm && -w /dev/kvm ]] || {
    echo "This test requires x86_64 Linux with KVM access" >&2
    exit 1
}
for tool in qemu-system-x86_64 qemu-img genisoimage ssh ssh-keygen go curl sha256sum timeout tar; do
    command -v "$tool" >/dev/null || { echo "Missing $tool" >&2; exit 1; }
done
cache=$PWD/dist/vm-cache
mkdir -p "$cache"
work=$(mktemp -d "$cache/run.XXXXXXXX")
pid=
cleanup() {
    if [[ -n $pid ]]; then
        kill "$pid" 2>/dev/null || true
        wait "$pid" || true
    fi
    if [[ $1 != 0 && ! -e $work/known_hosts ]]; then
        tail -n 30 "$work/serial.log" 2>/dev/null || true
    fi
    rm -rf -- "$work"
}
trap 'cleanup $?' EXIT
trap 'exit 130' INT TERM

source scripts/integration/images.sh
image=$cache/$distro.img
if [[ $distro == ubuntu ]]; then image=$cache/noble.img; fi
fetch_image "$distro" "$image"
if $lifecycle; then fetch_image ubuntu "$cache/noble.img"; fi
CGO_ENABLED=0 go build -o "$work/tank" ./cmd/tank
ssh-keygen -q -t ed25519 -N '' -f "$work/key"
echo 'instance-id: tank-integration' > "$work/meta-data"
cat > "$work/user-data" <<CLOUD
#cloud-config
users:
  - name: tester
    shell: /bin/bash
    sudo: ALL=(ALL) NOPASSWD:ALL
    ssh_authorized_keys:
      - $(cat "$work/key.pub")
write_files:
  - path: /etc/tank-integration-guest
    content: "$distro"
CLOUD
if [[ $distro == arch ]]; then
    # QEMU seeds the clock from the host. User networking may block NTP,
    # leaving the Arch cloud image waiting indefinitely before starting SSH.
    cat >> "$work/user-data" <<'CLOUD'
bootcmd:
  - [systemctl, stop, --no-block, systemd-time-wait-sync.service]
  - [systemctl, start, --no-block, sshd.service]
CLOUD
fi
genisoimage -quiet -output "$work/seed.iso" -volid cidata -joliet -rock "$work/user-data" "$work/meta-data"
qemu-img create -q -f qcow2 -F qcow2 -b "$image" "$work/disk" 32G
port=$((20000 + RANDOM))
echo "Booting $distro on KVM"
qemu-system-x86_64 -accel kvm -cpu host -smp 4 -m 6144 -display none -no-reboot \
    -serial "file:$work/serial.log" -monitor none \
    -drive "file=$work/disk,if=virtio,format=qcow2,cache=unsafe" \
    -drive "file=$work/seed.iso,media=cdrom,readonly=on,format=raw" \
    -nic "user,model=virtio-net-pci,hostfwd=tcp:127.0.0.1:$port-:22" &
pid=$!
guest() {
    timeout 20m ssh -F /dev/null -o BatchMode=yes -o IdentitiesOnly=yes \
        -o ConnectTimeout=5 -o LogLevel=ERROR -o StrictHostKeyChecking=accept-new \
        -o "UserKnownHostsFile=$work/known_hosts" -p "$port" -i "$work/key" tester@127.0.0.1 "$@"
}
# SSH and package managers can consume a script streamed on stdin.
guest_script() {
    guest 'cat >test.sh && bash -euo pipefail test.sh </dev/null'
}
deadline=$((SECONDS + 180))
until guest true 2>/dev/null; do
    kill -0 "$pid" && (( SECONDS < deadline )) || { echo "VM did not boot" >&2; exit 1; }
    sleep 2
done
guest 'sudo cloud-init status --wait && cat >tank && chmod +x tank' < "$work/tank"
guest_script < scripts/integration/setup.sh
# A new login activates the supplementary groups granted by usermod.
guest_script < scripts/integration/verify.sh
echo "PASS: $distro doctor and setup"

if $lifecycle; then
    tar -cf - share/layers share/bases | guest 'tar -xf -'
    guest 'mkdir -p images && cat >images/noble.img' < "$cache/noble.img"
    guest 'cat >lifecycle.py && python3 -u lifecycle.py' < scripts/integration/lifecycle.py
    echo "PASS: $distro nested lifecycle"
fi
