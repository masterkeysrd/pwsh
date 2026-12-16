param(
    [Parameter(Mandatory = $true)]
    [string]$InputFile,

    [Parameter(Mandatory = $true)]
    [string]$OutputFile
)

$ErrorActionPreference = 'Stop'

function Convert-StreamName {
    param([System.Management.Automation.Language.RedirectionStream]$Stream)
    switch ($Stream.ToString()) {
        'All'         { return '*' }
        'Output'      { return '1' }
        'Error'       { return '2' }
        'Warning'     { return '3' }
        'Verbose'     { return '4' }
        'Debug'       { return '5' }
        'Information' { return '6' }
        default       { return '' }
    }
}

$rawJson = [System.IO.File]::ReadAllText($InputFile, [System.Text.UTF8Encoding]::new($false))
$cases = ConvertFrom-Json -InputObject $rawJson
if ($cases -isnot [System.Array]) {
    $cases = @($cases)
}

$results = New-Object System.Collections.Generic.List[object]

foreach ($c in $cases) {
    $tokens = $null
    $errors = $null
    $ast = $null
    $errIds = @()
    try {
        $ast = [System.Management.Automation.Language.Parser]::ParseInput([string]$c.src, [ref]$tokens, [ref]$errors)
        if ($null -ne $errors) {
            $errIds = @($errors | ForEach-Object { [string]$_.ErrorId })
        }
    } catch {
        $errIds = @('ParseException')
    }

    $cmds = New-Object System.Collections.Generic.List[object]
    $invokes = New-Object System.Collections.Generic.List[object]
    if ($null -ne $ast) {
    $found = $ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.CommandAst] }, $true)
    foreach ($cmd in $found) {
        $invOp = ''
        switch ($cmd.InvocationOperator.ToString()) {
            'Ampersand' { $invOp = '&' }
            'Dot'       { $invOp = '.' }
        }

        $cmdName = $cmd.GetCommandName()
        $isStatic = ($null -ne $cmdName)
        if ($null -eq $cmdName) {
            $cmdName = ''
        }

        $hasSplat = $false
        $hasStopParsing = $false
        foreach ($elem in $cmd.CommandElements) {
            if ($elem -is [System.Management.Automation.Language.VariableExpressionAst] -and $elem.Splatted) {
                $hasSplat = $true
            }
            if ($elem -is [System.Management.Automation.Language.UsingExpressionAst] -and
                $elem.SubExpression -is [System.Management.Automation.Language.VariableExpressionAst] -and
                $elem.SubExpression.Splatted) {
                $hasSplat = $true
            }
            if ($elem -is [System.Management.Automation.Language.StringConstantExpressionAst] -and $elem.Extent.Text -eq '--%') {
                $hasStopParsing = $true
            }
        }

        $redirs = New-Object System.Collections.Generic.List[object]
        foreach ($r in $cmd.Redirections) {
            $stream = Convert-StreamName $r.FromStream
            $append = $false
            $merge = ''
            if ($r -is [System.Management.Automation.Language.FileRedirectionAst]) {
                $append = [bool]$r.Append
            } elseif ($r -is [System.Management.Automation.Language.MergingRedirectionAst]) {
                $merge = Convert-StreamName $r.ToStream
            }
            $redirs.Add([ordered]@{
                stream = $stream
                append = $append
                merge  = $merge
            })
        }

        $cmds.Add([ordered]@{
            inv_op           = $invOp
            static_name      = $cmdName
            is_static        = $isStatic
            has_splat        = $hasSplat
            has_stop_parsing = $hasStopParsing
            redirs           = $redirs.ToArray()
        })
    }

    $foundInv = $ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.InvokeMemberExpressionAst] }, $true)
    foreach ($inv in $foundInv) {
        $targetType = ''
        if ($inv.Expression -is [System.Management.Automation.Language.TypeExpressionAst]) {
            $targetType = [string]$inv.Expression.TypeName.FullName
        }
        $memberName = ''
        if ($inv.Member -is [System.Management.Automation.Language.StringConstantExpressionAst]) {
            $memberName = [string]$inv.Member.Value
        }
        $argCount = 0
        if ($null -ne $inv.Arguments) {
            $argCount = $inv.Arguments.Count
        }
        $invokes.Add([ordered]@{
            static      = [bool]$inv.Static
            target_type = $targetType
            member      = $memberName
            arg_count   = $argCount
        })
    }
    }

    $results.Add([ordered]@{
        name      = [string]$c.name
        ok        = ($errIds.Count -eq 0)
        error_ids = $errIds
        commands  = $cmds.ToArray()
        invokes   = $invokes.ToArray()
    })
}

$outJson = ConvertTo-Json -InputObject $results.ToArray() -Depth 8
[System.IO.File]::WriteAllText($OutputFile, $outJson, [System.Text.UTF8Encoding]::new($false))
