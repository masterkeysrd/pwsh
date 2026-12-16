<#
.SYNOPSIS
    Sample advanced function exercising PowerShell 5.1+ syntax.
#>
[CmdletBinding(SupportsShouldProcess = $true)]
param(
    [Parameter(Mandatory, Position = 0, ValueFromPipeline = $true)]
    [ValidateNotNullOrEmpty()]
    [string[]]$Path = @('.'),

    [ValidateSet('Name', 'Length', 'LastWriteTime')]
    [string]$SortBy = 'Name',

    [switch]$IncludeHidden
)

begin {
    $results = [System.Collections.Generic.List[object]]::new()
    $startTime = Get-Date
}

process {
    :outer foreach ($item in $Path) {
        try {
            $params = @{
                Path        = $item
                ErrorAction = 'Stop'
            }
            if ($IncludeHidden) {
                $params['Force'] = $true
            }
            $entries = Get-ChildItem @params |
                Where-Object { -not $_.PSIsContainer -and $_.Length -gt 0 } |
                Sort-Object -Property $SortBy

            foreach ($e in $entries) {
                $results.Add($e)
            }
        } catch [System.IO.DirectoryNotFoundException], [System.UnauthorizedAccessException] {
            Write-Warning "Skipping '$item': $($_.Exception.Message)"
            continue outer
        } finally {
            Write-Verbose "Processed $item"
        }
    }
}

end {
    $elapsed = (Get-Date) - $startTime
    Write-Output "Collected $($results.Count) files in $($elapsed.TotalMilliseconds)ms"
    return $results
}
