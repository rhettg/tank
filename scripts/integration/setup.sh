# Only executed by host.sh inside a disposable guest.
set -euo pipefail
distro=$(cat /etc/tank-integration-guest)
test -c /dev/kvm || { echo "Nested KVM unavailable" >&2; exit 1; }
case "$distro" in
    ubuntu)
        stat -Lc %a /boot/vmlinuz >initial-mode
        echo 'APT::Get::Assume-Yes "true";' | sudo tee /etc/apt/apt.conf.d/99tank-test
        sudo apt-get -qq update ;;
    arch)
        sudo pacman -Sy --noconfirm ;;
    fedora)
        printf '%s\n' 'assumeyes=True' 'max_parallel_downloads=10' | sudo tee -a /etc/dnf/dnf.conf ;;
esac

echo "Checking clean guest and preview"
if ./tank doctor; then echo "Unexpected healthy guest"; exit 1; fi
./tank setup
test ! -e /var/lib/tank
if command -v virsh; then echo "Preview installed libvirt unexpectedly"; exit 1; fi

echo "Applying setup"
# pacman asks for confirmation. The other package managers use guest-local defaults.
status=0
./tank setup --apply <<<y >apply.log 2>&1 || status=$?
tail -n 25 apply.log
# The original session can still lack the groups just granted by setup.
if (( status != 0 )); then
    session=$(id -G | tr ' ' '\n' | sort)
    assigned=$(id -G "$USER" | tr ' ' '\n' | sort)
    if [[ $status != 1 || $session == "$assigned" ]]; then
        tail -n 100 apply.log
        exit 1
    fi
fi
