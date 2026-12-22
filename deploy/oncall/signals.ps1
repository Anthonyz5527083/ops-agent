[CmdletBinding(DefaultParameterSetName='Sample')]
param(
 [Parameter(Mandatory)][ValidatePattern('^[A-Za-z0-9][A-Za-z0-9._-]{0,126}$')][string]$SensorID,
 [Parameter(Mandatory,ParameterSetName='Sample')][ValidatePattern('^[A-Za-z0-9][A-Za-z0-9._-]{0,126}$')][string]$Node,
 [Parameter(Mandatory,ParameterSetName='Sample')][ValidateSet('inlet_c','fan_rpm','gpu_ecc_delta','node_not_ready','node_pressure','container_restarts_delta')][string]$Metric,
 [Parameter(Mandatory,ParameterSetName='Sample')][double]$Value,
 [Parameter(Mandatory,ParameterSetName='Sample')][DateTimeOffset]$MeasuredAt,
 [Parameter(ParameterSetName='Sample')][switch]$Simulated,
 [Parameter(Mandatory,ParameterSetName='Remove')][switch]$Remove
)
$ErrorActionPreference='Stop'
$body=@{data=@{}}
$body.data[$SensorID]=$null
if ($PSCmdlet.ParameterSetName -eq 'Sample') {
 if(![double]::IsFinite($Value)){throw 'Invalid number'}
 $reading=@{Node=$Node;Metric=$Metric.ToLowerInvariant();Value=$Value;At=$MeasuredAt.UtcDateTime.ToString('o');Simulated=[bool]$Simulated}
 $body.data[$SensorID]=$reading | ConvertTo-Json -Compress
}
$file=[IO.Path]::GetTempFileName()
try {
 [IO.File]::WriteAllText($file,($body | ConvertTo-Json -Compress))
 kubectl --context k3d-k8sgpt-lab --request-timeout=15s -n opsdesk-lab-1223 patch configmap opsdesk-sensors --type=merge --patch-file $file
 if ($LASTEXITCODE) {throw 'Telemetry submission failed'}
} finally { [IO.File]::Delete($file) }
