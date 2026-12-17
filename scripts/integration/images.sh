# Sourced by host.sh. Keep all publisher-specific image details here.
fetch_image() {
    local distro=$1 target=$2 url file manifest hash
    [[ -f $target ]] && return
    case "$distro" in
        ubuntu)
            url=https://cloud-images.ubuntu.com/noble/current
            file=noble-server-cloudimg-amd64.img
            manifest=SHA256SUMS ;;
        arch)
            url=https://geo.mirror.pkgbuild.com/images/latest
            file=Arch-Linux-x86_64-cloudimg.qcow2
            manifest=$file.SHA256 ;;
        fedora)
            url=https://download.fedoraproject.org/pub/fedora/linux/releases/44/Cloud/x86_64/images
            file=Fedora-Cloud-Base-Generic-44-1.7.x86_64.qcow2
            manifest=Fedora-Cloud-44-1.7-x86_64-CHECKSUM ;;
    esac
    echo "Downloading $file"
    curl -fsSL --retry 3 "$url/$manifest" -o "$work/sums"
    hash=$(awk -v f="$file" '
        $2 == f || $2 == "*" f {print $1}
        $1 == "SHA256" && $2 == "(" f ")" {print $4}
    ' "$work/sums")
    [[ $hash =~ ^[0-9a-f]{64}$ ]] || { echo "Missing checksum for $file" >&2; exit 1; }
    curl -fsSL --retry 3 "$url/$file" -o "$work/base"
    echo "$hash  $work/base" | sha256sum -c -
    mv "$work/base" "$target"
}
