using namespace System.Collections.Generic

enum Severity {
    Low = 1
    Medium = 2
    High = 3
}

class AuditRecord : System.Object {
    [string]$Message
    [Severity]$Level
    static [int]$TotalCount = 0

    AuditRecord([string]$msg, [Severity]$lvl) {
        $this.Message = $msg
        $this.Level = $lvl
        [AuditRecord]::TotalCount++
    }

    [string] Format() {
        return "[{0}] {1}" -f $this.Level, $this.Message
    }
}

function Write-AuditLog {
    param(
        [Parameter(Mandatory)]
        [AuditRecord]$Record,

        [string]$LogFile = 'audit.log'
    )

    $line = $Record.Format()
    switch ($Record.Level) {
        'High' {
            Write-Warning $line
            $line >> $LogFile
        }
        default {
            Write-Output $line 2>&1
        }
    }
}
