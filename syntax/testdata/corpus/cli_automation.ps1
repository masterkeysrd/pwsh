$ErrorActionPreference = 'Stop'
$utf8NoBom = [System.Text.UTF8Encoding]::new($false)
$tmp = [System.IO.Path]::GetTempFileName()

# Chained casts, [ref] parameters, and static .NET method calls.
$tokens = $null
$errs = $null
[void][System.Management.Automation.Language.Parser]::ParseInput('Get-Date', [ref]$tokens, [ref]$errs)
$n = [int][double]'3.7'

# Pipeline filtering with -in, -or, -match, and parenthesized member access.
$files = Get-ChildItem -Path '.' -Recurse -ErrorAction SilentlyContinue |
    Where-Object { $_.Extension -in '.go', '.ps1', '.md' -or $_.Name -match '^(Makefile|README)' } |
    Select-Object -First 10 -ExpandProperty FullName

# Process invocation via .NET ProcessStartInfo and MemoryStream.
$psi = [System.Diagnostics.ProcessStartInfo]::new('git', 'status --short')
$psi.RedirectStandardOutput = $true
$psi.UseShellExecute = $false

# Here-string piped to a native command inside try/finally.
try {
    $msg = @'
feat(demo): sample commit title

Body text with $literal and `backtick` preserved.
'@
    [System.IO.File]::WriteAllText($tmp, $msg, $utf8NoBom)
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }
} finally {
    Remove-Item -LiteralPath $tmp -ErrorAction SilentlyContinue
}
