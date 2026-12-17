# Only executed by host.sh inside a disposable guest.
set -euo pipefail
test -f /etc/tank-integration-guest
echo "Verifying the new login"
./tank doctor
./tank setup
./tank setup --apply
test -w /var/lib/tank
if [[ -e initial-mode ]]; then test "$(stat -Lc %a /boot/vmlinuz)" = "$(cat initial-mode)"; fi
echo "Checking recovery from a stopped network"
virsh -c qemu:///system net-destroy default
virsh -c qemu:///system net-autostart default --disable
if ./tank doctor; then echo "Missed a stopped network"; exit 1; fi
./tank setup --apply
./tank doctor
virsh -c qemu:///system net-list --autostart --name | grep -Fx default
