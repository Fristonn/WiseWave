param(
    [Parameter(Mandatory)]
    [string]$Version,

    [Parameter(Mandatory)]
    [string[]]$Archives
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false

function Invoke-Git {
    & git @args
    if ($LASTEXITCODE -ne 0) { throw "Git command failed: $($args[0])" }
}

$sourceIndex = $env:GIT_INDEX_FILE
$archiveIndex = Join-Path ([IO.Path]::GetTempPath()) ('wisewave-update-' + [guid]::NewGuid().ToString('N') + '.index')
try {
    $env:GIT_INDEX_FILE = $archiveIndex
    Invoke-Git read-tree --empty
    foreach ($archive in $Archives) {
        $name = Split-Path -Leaf $archive
        $blob = Invoke-Git hash-object -w --no-filters -- $archive
        Invoke-Git update-index --add --cacheinfo "100644,$blob,$name"
    }
    $tree = Invoke-Git write-tree
} finally {
    $env:GIT_INDEX_FILE = $sourceIndex
    if (Test-Path -LiteralPath $archiveIndex) { Remove-Item -LiteralPath $archiveIndex }
}

$tagRef = "refs/tags/mygo-archives-$Version-$tree"
$existing = Invoke-Git ls-remote --refs origin $tagRef
if ($existing) {
    ($existing -split '\s+')[0]
    return
}

$archiveCommit = Invoke-Git -c user.name=github-actions -c user.email=41898282+github-actions[bot]@users.noreply.github.com commit-tree $tree -m "WiseWave $Version MyGo update archives"
Invoke-Git push origin "${archiveCommit}:$tagRef" | Out-Host
$archiveCommit
