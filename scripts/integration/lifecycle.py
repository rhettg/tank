"""Exercise the public CLI as a regular user in a disposable test host."""

import json
import os
import subprocess
import threading
import time
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

HOME = Path.home()
PROJECT = HOME / "smoke"


def tank(*args):
    print("+ tank", *args)
    result = subprocess.run([HOME / "tank", *args], cwd=PROJECT, capture_output=True)
    if result.returncode:
        # Keep progress bars out of failure reports, but preserve diagnostics.
        for stream in (result.stdout, result.stderr):
            print(stream[-4096:].decode(errors="replace"))
        result.check_returncode()
    return result.stdout


def instance():
    return json.loads(tank("status", "--json"))["instance"]


def listed():
    return any(vm["name"] == PROJECT.name for vm in json.loads(tank("ls", "--json")) or [])


def stop():
    tank("stop")
    deadline = time.monotonic() + 90
    while instance()["running"]:
        if time.monotonic() >= deadline:
            raise TimeoutError("VM still running after tank stop")
        time.sleep(2)


def exercise(base):
    tank("init", base)
    layer = PROJECT / "layers" / "90-smoke"
    marker = layer / "files" / "etc" / "tank-test"
    marker.parent.mkdir(parents=True)
    marker.write_text("original\n")
    (layer / "volumes").mkdir()
    (layer / "volumes/data").write_text("mount: /mnt/data\nsize: 256M\n")
    tank("layers")
    tank("build")
    assert not instance()["exists"], "building started an instance"

    tank("start", "--memory", "2048")
    assert instance()["running"] and listed(), "started VM missing"
    tank(
        "ssh", "--",
        "grep -Fx original /etc/tank-test && mountpoint -q /mnt/data"
        " && touch ~/temporary && echo saved | sudo tee /mnt/data/record",
    )
    stop()

    # SSH should restart the same VM with its writable disk intact.
    tank("ssh", "--", "test -f ~/temporary")
    tank("destroy")
    assert not instance()["exists"] and not listed(), "destroy left an instance"

    # Recreate after editing a layer. Only persistent data should survive.
    marker.write_text("updated\n")
    tank("start", "--memory", "2048")
    tank(
        "ssh", "--",
        "grep -Fx updated /etc/tank-test && test ! -e ~/temporary"
        " && grep -Fx saved /mnt/data/record",
    )
    tank("destroy")
    assert not listed(), "recreated VM was not removed"


if __name__ == "__main__":
    if not Path("/etc/tank-integration-guest").exists():
        raise SystemExit("Run through scripts/integration/host.sh")
    os.environ.update(TANK_BUILD_MEM_MB="2048", TANK_BUILD_ROOT_SIZE="8G")
    PROJECT.mkdir()
    subprocess.run(
        ["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", HOME / ".ssh/id_ed25519"],
        check=True,
    )
    # Exercise Tank's normal download path using the verified local image.
    handler = partial(SimpleHTTPRequestHandler, directory=HOME / "images")
    with ThreadingHTTPServer(("127.0.0.1", 0), handler) as server:
        threading.Thread(target=server.serve_forever, daemon=True).start()
        exercise(f"http://127.0.0.1:{server.server_port}/noble.img")
