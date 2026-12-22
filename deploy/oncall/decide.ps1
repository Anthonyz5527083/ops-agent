param(
  [Parameter(Mandatory)][ValidatePattern('^[a-zA-Z0-9]{12}$')][string]$CaseID,
  [ValidatePattern('^[a-zA-Z0-9]{20,64}$')][string]$Token,
  [Parameter(Mandatory)][ValidateSet('approve','reject')][string]$Action
)
$ErrorActionPreference='Stop'
if(!$Token){$Token=Read-Host 'Plan code (local lab only)' -MaskInput}
if($Token -cnotmatch '^[A-Z2-7]{20,64}$'){throw 'Invalid plan code'}
$target='k3d-k8sgpt-lab'
$namespace='opsdesk-lab-1223'
$action=$Action.ToLowerInvariant()
$patch=@{data=@{approve=$null;reject=$null}}
$patch.data[$action]="$CaseID/$Token"
$file=[IO.Path]::GetTempFileName()
try {
 [IO.File]::WriteAllText($file,($patch | ConvertTo-Json -Compress))
 kubectl --context $target -n $namespace patch configmap opsdesk-decision --type=merge --patch-file $file
 if ($LASTEXITCODE) {throw 'Decision submission failed'}
} finally { [IO.File]::Delete($file) }
