# Windows PowerShell 5.1 and PowerShell 7. Keep settings local when piped to iex.
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    $profileDir = $env:USERPROFILE
    if (!$profileDir -or ![IO.Path]::IsPathRooted($profileDir)) {
        throw 'USERPROFILE must be an absolute path.'
    }

    $cpu = $env:PROCESSOR_ARCHITEW6432
    if (!$cpu) { $cpu = $env:PROCESSOR_ARCHITECTURE }
    $arch = switch ($cpu) {
        'AMD64' { 'amd64' }
        'ARM64' { 'arm64' }
        default { throw "Unsupported Windows architecture: $cpu" }
    }

    $releases = 'https://github.com/playmoweb/kimai-cli/releases'
    $temp = Join-Path ([IO.Path]::GetTempPath()) ([IO.Path]::GetRandomFileName())
    New-Item -ItemType Directory -Path $temp | Out-Null
    try {
        $manifest = Join-Path $temp 'checksums.txt'
        Invoke-WebRequest -UseBasicParsing "$releases/latest/download/checksums.txt" -OutFile $manifest
        $pattern = '^([a-fA-F0-9]{64})[ \t]+(kimai_([0-9]+\.[0-9]+\.[0-9]+)_windows_' + $arch + '\.zip)$'
        $lines = @(Select-String -LiteralPath $manifest -Pattern $pattern -CaseSensitive)
        if ($lines.Count -ne 1) { throw "Expected one Windows $arch archive in checksums.txt." }
        $fields = $lines[0].Matches[0].Groups
        $digest, $name, $version = $fields[1].Value, $fields[2].Value, $fields[3].Value
        $archive = Join-Path $temp $name
        Invoke-WebRequest -UseBasicParsing "$releases/download/v$version/$name" -OutFile $archive
        if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $digest) {
            throw "SHA-256 verification failed for $name."
        }

        # Extract only the two expected files, without trusting ZIP paths on disk.
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        $zip = [IO.Compression.ZipFile]::OpenRead($archive)
        try {
            foreach ($path in 'kimai.exe', 'skills/kimai/SKILL.md') {
                $entry = $zip.GetEntry($path)
                if (!$entry -or !$entry.Length) { throw "Missing or empty $path in $name." }
                [IO.Compression.ZipFileExtensions]::ExtractToFile($entry, (Join-Path $temp $entry.Name))
            }
        } finally {
            $zip.Dispose()
        }

        $bin = Join-Path $profileDir '.local/bin'
        $targets = @(
            (Join-Path $bin 'kimai.exe')
            (Join-Path $profileDir '.agents/skills/kimai/SKILL.md')
            (Join-Path $profileDir '.claude/skills/kimai/SKILL.md')
        )
        foreach ($target in $targets) {
            if (Test-Path -LiteralPath $target -PathType Container) { throw "Expected a file at $target." }
            [IO.Directory]::CreateDirectory((Split-Path -Parent $target)) | Out-Null
        }
        foreach ($target in $targets) {
            $source = Join-Path $temp ([IO.Path]::GetFileName($target))
            $stage = "$target.$([IO.Path]::GetRandomFileName())"
            try {
                [IO.File]::Copy($source, $stage)
                Move-Item -LiteralPath $stage -Destination $target -Force
            } finally {
                [IO.File]::Delete($stage)
            }
        }
    } finally {
        Remove-Item -LiteralPath $temp -Recurse -Force
    }

    Write-Host "Installed Kimai CLI v$version in $bin and the skill for Codex and Claude Code."
    if (($env:Path -split ';') -notcontains $bin) {
        Write-Host "Add $bin to your user PATH to run kimai from any terminal."
    }
    Write-Host 'Open a new agent session to use the skill.'
}
