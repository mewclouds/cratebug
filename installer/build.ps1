param(
    [string]$Tag = ''
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$build = Join-Path $root 'build'
$stage = Join-Path $build 'stage'
New-Item -ItemType Directory -Force -Path $stage | Out-Null

$source = Get-Content (Join-Path $root 'update.go') -Raw
if ($source -notmatch 'appVersion\s*=\s*"([^"]+)"') {
    throw 'appVersion was not found in update.go.'
}
$version = $Matches[1]
$core = ($Tag.TrimStart('v') -split '-')[0]
if ($Tag -and $core -ne $version) {
    throw "Tag $Tag does not match appVersion $version."
}

Push-Location $root
try {
    go tool viva build --target windows --arch amd64 -o (Join-Path $stage 'cratebug.exe')
    if ($LASTEXITCODE -ne 0) {
        throw "viva build failed with exit code $LASTEXITCODE."
    }
} finally {
    Pop-Location
}
& (Join-Path $PSScriptRoot 'build-pakvals.ps1') -Destination $stage
Copy-Item (Join-Path $root 'LICENSE') $stage -Force

magick (Join-Path $root 'assets\cratebug-icon.png') -define icon:auto-resize=256,128,64,48,32,16 (Join-Path $stage 'cratebug.ico')
if ($LASTEXITCODE -ne 0) {
    throw "magick failed with exit code $LASTEXITCODE."
}

$metadata = Invoke-RestMethod 'https://builds.dotnet.microsoft.com/dotnet/release-metadata/10.0/releases.json'
$runtime = $metadata.releases | Where-Object { $_.runtime.version -like '10.*' } | Select-Object -First 1
$file = $runtime.runtime.files | Where-Object { $_.rid -eq 'win-x64' -and $_.name -like '*.exe' } | Select-Object -First 1
if (-not $file) {
    throw 'The release metadata lists no .NET 10 x64 runtime installer.'
}
$runtimePath = Join-Path $build $file.name
Invoke-WebRequest $file.url -OutFile $runtimePath
$hash = (Get-FileHash $runtimePath -Algorithm SHA512).Hash.ToLowerInvariant()
if ($hash -ne $file.hash) {
    throw 'The .NET runtime installer does not match its published hash.'
}

$installer = Join-Path $build "cratebug-$version-windows-amd64-setup.exe"
makensis "/DVERSION=$version" "/DSTAGE=$stage" "/DRUNTIME=$runtimePath" "/DRUNTIME_VERSION=$($runtime.runtime.version)" "/DOUT=$installer" (Join-Path $root 'installer\cratebug.nsi')
if ($LASTEXITCODE -ne 0) {
    throw "makensis failed with exit code $LASTEXITCODE."
}

$zip = Join-Path $build 'cratebug-windows-amd64.zip'
if (Test-Path $zip) {
    Remove-Item $zip
}
Add-Type -AssemblyName System.IO.Compression.FileSystem
$archive = [System.IO.Compression.ZipFile]::Open($zip, 'Create')
try {
    Get-ChildItem $stage -File | ForEach-Object {
        [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive, $_.FullName, $_.Name) | Out-Null
    }
} finally {
    $archive.Dispose()
}

Write-Host "installer $installer"
Write-Host "zip       $zip"
