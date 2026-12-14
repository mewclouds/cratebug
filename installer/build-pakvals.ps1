param(
    [string]$Destination = (Join-Path $PSScriptRoot '..\build')
)

$ErrorActionPreference = 'Stop'
$revision = '539794956d107e2c8d5de12fb9a51f1e1394772f'
$checkout = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) "pakvals-$([guid]::NewGuid())")
try {
    git clone --quiet --depth 1 --revision=$revision https://github.com/mewclouds/pakvals.git $checkout.FullName
    if ($LASTEXITCODE -ne 0) {
        throw "Could not fetch Pakvals at $revision."
    }

    dotnet publish (Join-Path $checkout.FullName 'Pakvals.csproj') -c Release -r win-x64 --self-contained false -p:DebugType=None -o $Destination
    if ($LASTEXITCODE -ne 0) {
        throw "Pakvals publish failed with exit code $LASTEXITCODE."
    }
    Copy-Item (Join-Path $checkout.FullName 'LICENSE') (Join-Path $Destination 'Pakvals-LICENSE') -Force
    Copy-Item (Join-Path $checkout.FullName 'NOTICE.md') (Join-Path $Destination 'Pakvals-NOTICE.md') -Force

    $reply = '{"id":"0","operation":"version"}' | & (Join-Path $Destination 'Pakvals.exe') | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0 -or $reply.protocol_version -ne 2) {
        throw "Pakvals at $revision did not report protocol version 2."
    }
} finally {
    Remove-Item -LiteralPath $checkout.FullName -Recurse -Force
}
