$ErrorActionPreference = "Stop"

$Repo = "Mobytok/mobytok-cli"
$InstallDir = if ($env:MT_INSTALL_DIR) { $env:MT_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "Programs\mt" }

$Arch = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture) {
  "X64"   { "amd64" }
  "Arm64" { "arm64" }
  default { throw "Unsupported architecture: $_" }
}

$Tag = if ($env:MT_VERSION) {
  $env:MT_VERSION
} else {
  (Invoke-RestMethod "https://api.github.com/repos/$Repo/releases/latest").tag_name
}

$Ver = $Tag.TrimStart("v")
$Asset = "mt_${Ver}_windows_${Arch}.zip"
$Base = "https://github.com/$Repo/releases/download/$Tag"

$Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("mt-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $Tmp | Out-Null
try {
  $ZipPath = Join-Path $Tmp $Asset
  $SumPath = Join-Path $Tmp "checksums.txt"
  Invoke-WebRequest "$Base/$Asset" -OutFile $ZipPath
  Invoke-WebRequest "$Base/checksums.txt" -OutFile $SumPath

  $Expected = (Get-Content $SumPath | Where-Object { $_ -match "\s+\*?$([regex]::Escape($Asset))$" } | ForEach-Object { ($_ -split "\s+")[0] } | Select-Object -First 1)
  $Actual = (Get-FileHash $ZipPath -Algorithm SHA256).Hash.ToLower()
  if (-not $Expected -or $Actual -ne $Expected.ToLower()) {
    throw "Checksum verification failed for $Asset"
  }

  Expand-Archive -Path $ZipPath -DestinationPath $Tmp -Force
  New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
  Copy-Item (Join-Path $Tmp "mt.exe") (Join-Path $InstallDir "mt.exe") -Force
  Write-Host "Installed mt $Tag to $InstallDir\mt.exe"
} finally {
  Remove-Item $Tmp -Recurse -Force -ErrorAction SilentlyContinue
}
