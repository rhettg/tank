#!/usr/bin/env bash
# Run Tank inside a disposable Ubuntu VM. Never run the guest commands locally.
set -euo pipefail
if (( $# > 1 )) || [[ $# == 1 && $1 != --lifecycle ]]; then
    echo "Usage: $0 [--lifecycle]" >&2
    exit 2
fi
cd "$(dirname "$0")/../.."
[[ $(uname -m) == x86_64 && -r /dev/kvm && -w /dev/kvm ]] || {
    echo "This test requires x86_64 Linux with KVM access" >&2
    exit 1
}
for tool in qemu-system-x86_64 qemu-img genisoimage ssh ssh-keygen go curl sha256sum timeout; do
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

image=$cache/noble.img
url=https://cloud-images.ubuntu.com/noble/current
file=noble-server-cloudimg-amd64.img
if [[ ! -f $image ]]; then
    curl -fsSL --retry 3 "$url/SHA256SUMS" -o "$work/sums"
    hash=$(awk -v f="*$file" '$2 == f {print $1}' "$work/sums")
    [[ $hash =~ ^[0-9a-f]{64}$ ]]
    curl -fsSL --retry 3 "$url/$file" -o "$work/base"
    echo "$hash  $work/base" | sha256sum -c -
    mv "$work/base" "$image"
fi
CGO_ENABLED=0 go build -o "$work/tank" ./cmd/tank
ssh-keygen -q -t ed25519 -N '' -f "$work/key"
echo 'instance-id: tank-integration' > "$work/meta-data"
cat > "$work/user-data" <<CLOUD
#cloud-config
ssh_authorized_keys:
  - $(cat "$work/key.pub")
write_files:
  - path: /etc/apt/apt.conf.d/99tank-test
    content: |
      APT::Get::Assume-Yes "true";
      Acquire::Retries "3";
CLOUD
genisoimage -quiet -output "$work/seed.iso" -volid cidata -joliet -rock "$work/user-data" "$work/meta-data"
qemu-img create -q -f qcow2 -F qcow2 -b "$image" "$work/disk" 32G
port=$((20000 + RANDOM))
echo "Booting Ubuntu 24.04 on KVM"
qemu-system-x86_64 -accel kvm -cpu host -smp 4 -m 6144 -display none -no-reboot \
    -serial "file:$work/serial.log" -monitor none \
    -drive "file=$work/disk,if=virtio,format=qcow2,cache=unsafe" \
    -drive "file=$work/seed.iso,media=cdrom,readonly=on,format=raw" \
    -nic "user,model=virtio-net-pci,hostfwd=tcp:127.0.0.1:$port-:22" &
pid=$!
guest() {
    timeout 20m ssh -F /dev/null -o BatchMode=yes -o IdentitiesOnly=yes \
        -o ConnectTimeout=5 -o LogLevel=ERROR -o StrictHostKeyChecking=accept-new \
        -o "UserKnownHostsFile=$work/known_hosts" -p "$port" -i "$work/key" ubuntu@127.0.0.1 "$@"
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
guest 'cloud-init status --wait && cat >tank && chmod +x tank' < "$work/tank"
guest_script <<'GUEST'
echo "Checking the clean guest"
kernel_mode=$(stat -Lc %a /boot/vmlinuz)
echo "$kernel_mode" >initial-mode
test -c /dev/kvm || { echo "Nested KVM unavailable in guest" >&2; exit 1; }
if ./tank doctor >before 2>&1; then echo "Unexpected healthy guest"; exit 1; fi
cat before
grep -q 'Install libvirt' before
./tank setup | tee plan
grep -q 'sudo apt-get install' plan
test ! -e /var/lib/tank
if command -v virsh; then echo "Preview installed libvirt unexpectedly"; exit 1; fi
sudo apt-get -qq update </dev/null
echo "Applying setup"
status=0
./tank setup --apply </dev/null >apply.log 2>&1 || status=$?
tail -n 30 apply.log
if (( status != 0 )); then
    grep -q 'Log out and back in' apply.log || { tail -n 100 apply.log; exit 1; }
    grep -q 'Error: host checks failed' apply.log
fi
GUEST

# New login activates the groups granted by usermod.
guest_script <<'GUEST'
echo "Verifying the new login"
./tank doctor
./tank setup | tee second-plan
grep -q 'Host checks passed' second-plan
./tank setup --apply
test -w /var/lib/tank
test "$(stat -c %U:%G:%a /var/lib/tank)" = root:libvirt:2775
for group in libvirt kvm; do id -nG | tr ' ' '\n' | grep -Fx "$group"; done
test "$(stat -Lc %a /boot/vmlinuz)" = "$(cat initial-mode)"
virsh -c qemu:///system net-info default
echo "Checking recovery from a stopped network"
virsh -c qemu:///system net-destroy default
virsh -c qemu:///system net-autostart default --disable
if ./tank doctor >stopped 2>&1; then echo "Missed a stopped network"; exit 1; fi
grep -q "Default network active" stopped
./tank setup --apply
virsh -c qemu:///system net-info default >network
grep -E '^Active: +yes' network
grep -E '^Autostart: +yes' network
GUEST
echo "PASS: doctor and setup"

if [[ ${1:-} == --lifecycle ]]; then
    # Reuse the verified image as the inner base, without a second download.
    guest 'mkdir -p /var/lib/tank/images && cat >/var/lib/tank/images/noble.img' < "$image"
    guest_script <<'GUEST'
export TANK_BUILD_MEM_MB=2048 TANK_BUILD_ROOT_SIZE=8G
ssh-keygen -q -t ed25519 -N '' -f ~/.ssh/id_ed25519
mkdir -p smoke/layers/10-test/files/etc
echo 'noble.img' > smoke/BASE
echo 'from-layer' > smoke/layers/10-test/files/etc/tank-test
cat > smoke/cloud-init.yaml <<CLOUD
#cloud-config
ssh_authorized_keys:
  - $(cat ~/.ssh/id_ed25519.pub)
CLOUD
cd smoke
../tank build 2>&1 | tr '\r' '\n' | grep -v '[█░]'
../tank start --memory 2048
../tank ssh -- cat /etc/tank-test | tee result
grep -Fx from-layer result
../tank stop
for _ in {1..60}; do
    state=$(virsh -c qemu:///system domstate tank-smoke)
    if [[ $state == 'shut off' ]]; then break; fi
    sleep 1
done
test "$state" = 'shut off'
../tank destroy
test ! -e /var/lib/tank/instances/smoke
domains=$(virsh -c qemu:///system list --all --name)
if grep -Fxq tank-smoke <<<"$domains"; then exit 1; fi
echo "PASS: nested lifecycle"
GUEST
fi
