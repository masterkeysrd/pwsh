[CmdletBinding()]
param(
    [string]$Target = $env:TARGET_HOST ?? 'localhost',
    [int]$Retries = 3
)

begin {
    $label = $Retries -gt 1 ? 'multi-try' : 'single-try'
    $effectiveTarget = $null
    $effectiveTarget ??= $Target
}

process {
    $first = ${effectiveTarget}?.Trim()
    Test-Connection -TargetName $first -Count 1 && Write-Output "OK ($label)" || Write-Warning "FAIL ($label)"
}

clean {
    Write-Verbose "Cleaned up session for $effectiveTarget"
}
