param(
    [Parameter(Mandatory)][string]$InputPath
)
$ErrorActionPreference = 'Stop'
$data = Get-Content -LiteralPath $InputPath -Raw | ConvertFrom-Json
$orders = @($data.orders | Where-Object { $_ })
$transfers = @($data.transfers | Where-Object { $_ })
foreach ($order in $orders) {
    if (!$order.id -or !$order.reference -or !$order.recipientUid -or [decimal]$order.amount -le 0 -or !$order.createdAt -or !$order.expiresAt) {
        throw 'Order requires id, reference, recipientUid, positive amount, createdAt and expiresAt.'
    }
    if ([datetimeoffset]$order.expiresAt -le [datetimeoffset]$order.createdAt) {
        throw 'Order expiry must follow creation.'
    }
}
foreach ($transfer in $transfers) {
    if (!$transfer.id -or !$transfer.recipientUid -or !$transfer.timestamp -or [decimal]$transfer.amount -le 0) {
        throw 'Transfer requires id, recipientUid, timestamp and positive amount.'
    }
    $null = [datetimeoffset]$transfer.timestamp
}
foreach ($order in $orders) {
    $matches = @($transfers | Where-Object {
        $_.status -ceq 'completed' -and $_.asset -ceq 'USDT' -and
        $_.recipientUid -ceq $order.recipientUid -and $_.reference -ceq $order.reference -and
        [datetimeoffset]$_.timestamp -ge [datetimeoffset]$order.createdAt
    })
    $sameReference = @($orders | Where-Object {
        $_.recipientUid -ceq $order.recipientUid -and $_.reference -ceq $order.reference
    })
    $status = 'unmatched'
    if ($matches.Count -gt 1 -or $sameReference.Count -gt 1) {
        $status = 'ambiguous'
    } elseif ($matches.Count -eq 1) {
        $transfer = $matches[0]
        if (@($transfers | Where-Object { $_.id -ceq $transfer.id }).Count -gt 1) {
            $status = 'ambiguous'
        } elseif ([datetimeoffset]$transfer.timestamp -ge [datetimeoffset]$order.expiresAt) {
            $status = 'late'
        } elseif ([decimal]$transfer.amount -lt [decimal]$order.amount) {
            $status = 'underpaid'
        } elseif ([decimal]$transfer.amount -gt [decimal]$order.amount) {
            $status = 'overpaid'
        } else {
            $status = 'exact'
        }
    }
    [pscustomobject]@{
        orderId = $order.id
        status = $status
        transferIds = @($matches | ForEach-Object { $_.id })
    }
}

