# Shared helpers for the Windows ffmpeg SDK scripts (004 / M1).
#
# Everything downloaded for the build must go through Get-VerifiedDownload:
# a fixed URL plus a pinned SHA-256, and a non-zero exit on any mismatch.
# Keep this file ASCII-only so Windows PowerShell 5.1 (ANSI default) can
# dot-source it regardless of the console code page.

$ErrorActionPreference = 'Stop'

function Get-FileSha256 {
	param([Parameter(Mandatory = $true)][string]$Path)
	return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
}

# Assert-FileHash throws when the file is missing or the digest differs.
function Assert-FileHash {
	param(
		[Parameter(Mandatory = $true)][string]$Path,
		[Parameter(Mandatory = $true)][string]$Sha256
	)
	if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
		throw "missing file: $Path"
	}
	$want = $Sha256.ToLowerInvariant()
	$got = Get-FileSha256 -Path $Path
	if ($got -ne $want) {
		throw "sha256 mismatch for $Path (want $want, got $got)"
	}
	return $got
}

# Get-VerifiedDownload downloads $Url to $Dest unless it already exists, then
# verifies the pinned digest. Callers must pass a literal URL + SHA-256 pair
# from the script header (never a user-supplied URL).
function Get-VerifiedDownload {
	param(
		[Parameter(Mandatory = $true)][string]$Url,
		[Parameter(Mandatory = $true)][string]$Sha256,
		[Parameter(Mandatory = $true)][string]$Dest
	)
	if ((Test-Path -LiteralPath $Dest -PathType Leaf) -and ((Get-FileSha256 -Path $Dest) -eq $Sha256.ToLowerInvariant())) {
		Write-Host "==> cached $(Split-Path -Leaf $Dest) (sha256 ok)"
		return
	}
	$dir = Split-Path -Parent $Dest
	if ($dir) { New-Item -ItemType Directory -Force -Path $dir | Out-Null }
	if (Test-Path -LiteralPath $Dest) { Remove-Item -LiteralPath $Dest -Force }
	Write-Host "==> download $Url"
	$ProgressPreference = 'SilentlyContinue'
	Invoke-WebRequest -UseBasicParsing -Uri $Url -OutFile "$Dest.part"
	if (-not (Assert-FileHash -Path "$Dest.part" -Sha256 $Sha256)) {
		throw "download failed verification: $Url"
	}
	Move-Item -LiteralPath "$Dest.part" -Destination $Dest -Force
}

# Extract-Zip unpacks a zip archive with Expand-Archive (no external tools).
function Extract-Zip {
	param(
		[Parameter(Mandatory = $true)][string]$Zip,
		[Parameter(Mandatory = $true)][string]$Dest
	)
	if (Test-Path -LiteralPath $Dest) { Remove-Item -LiteralPath $Dest -Recurse -Force }
	New-Item -ItemType Directory -Force -Path $Dest | Out-Null
	Expand-Archive -LiteralPath $Zip -DestinationPath $Dest -Force
}

# Extract-TarXz uses the in-box bsdtar (Windows 10 1803+), which bundles xz.
function Extract-TarXz {
	param(
		[Parameter(Mandatory = $true)][string]$Tar,
		[Parameter(Mandatory = $true)][string]$Dest
)
	$tarExe = Join-Path $env:SystemRoot 'System32\tar.exe'
	if (-not (Test-Path -LiteralPath $tarExe)) {
		throw "tar.exe not found (Windows 10 1803+ required): $tarExe"
	}
	New-Item -ItemType Directory -Force -Path $Dest | Out-Null
	& $tarExe -xJf $Tar -C $Dest
	if ($LASTEXITCODE -ne 0) { throw "tar extraction failed: $Tar" }
}
