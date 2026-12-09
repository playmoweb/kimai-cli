"""Exercise the installers offline with the native release archive from the smoke job."""

import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile


def check(target, work):
    windows = target.startswith("windows_")
    suffix = target + (".zip" if windows else ".tar.gz")
    archive, = Path("dist").glob("kimai_*_" + suffix)
    home = work / "test user"
    home.mkdir()
    # Give snapshots a stable version and serve both downloads from local files.
    name = "kimai_1.2.3_" + suffix
    assets = work / "download/v1.2.3"
    assets.mkdir(parents=True)
    shutil.copyfile(archive, assets / name)
    manifest = work / "latest/download/checksums.txt"
    manifest.parent.mkdir(parents=True)
    digest = hashlib.sha256(archive.read_bytes()).hexdigest()
    manifest.write_text(f"{digest}  {name}\n", encoding="ascii")

    env = dict(os.environ, HOME=str(home), USERPROFILE=str(home), FIXTURE=str(work))
    if windows:
        command = ["pwsh", "-NoProfile", "-Command", r"""
            $ErrorActionPreference = 'Stop'
            function Invoke-WebRequest($Uri, $OutFile, [switch]$UseBasicParsing) {
                $path = $Uri -replace '^https://github.com/playmoweb/kimai-cli/releases/', ''
                Copy-Item -LiteralPath (Join-Path $env:FIXTURE $path) -Destination $OutFile
            }
            Get-Content -Raw ./install.ps1 | Invoke-Expression
        """]
    else:
        command = ["sh", "-c", r"""
            curl() {
                while [ "$1" != -o ]; do shift; done
                cp "$FIXTURE/${3#https://github.com/playmoweb/kimai-cli/releases/}" "$2"
            }
            . ./install.sh
        """]

    exe = "kimai.exe" if windows else "kimai"
    binary = home / ".local/bin" / exe
    skills = [home / agent / "skills/kimai/SKILL.md" for agent in (".agents", ".claude")]
    for _ in range(2):
        subprocess.run(command, env=env, check=True, timeout=30)
        assert binary.read_bytes() == (Path("dist/extracted") / exe).read_bytes()
        assert windows or os.access(binary, os.X_OK)
        for skill in skills:
            assert skill.read_bytes() == Path("skills/kimai/SKILL.md").read_bytes()
            skill.write_text("local edits", encoding="ascii")

    # A bad digest must fail before touching any existing files.
    binary.write_bytes(b"previous install")
    manifest.write_text(f"{'0' * 64}  {name}\n", encoding="ascii")
    result = subprocess.run(command, env=env, capture_output=True, timeout=30)
    assert result.returncode and b"SHA-256" in result.stderr, result
    assert binary.read_bytes() == b"previous install"
    assert all(skill.read_bytes() == b"local edits" for skill in skills)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        check(sys.argv[1], Path(tmp))
