# PowerShell 7.3+. Run only while the local lab desk is forwarded.
param(
 [Parameter(Mandatory)][ValidatePattern('^[A-Za-z0-9]{12}$')][string]$CaseID,
 [Parameter(Mandatory)][string]$Text,
 [ValidateRange(1024,65535)][int]$Port=18090,
 [switch]$DryRun
)
$ErrorActionPreference='Stop'
$Text=$Text.Trim()
if(!$Text -or $Text.Length -gt 300 -or $Text -match '[\p{Cc}\p{Cf}]'){throw 'Use a single line of 1-300 characters.'}
$library=Invoke-RestMethod -NoProxy -MaximumRedirection 0 -TimeoutSec 6 "http://127.0.0.1:$Port/api/knowledge"
if($library.Namespace -cne 'opsdesk-lab-1223' -or $library.Version -ne 1 -or $CaseID -cnotin $library.Entries.ID){throw 'Choose a verified case from the local knowledge tab.'}
$extra=@()
if($DryRun){$extra+=@('--dry-run=server')}
$patch=@{data=@{$CaseID=$Text}}|ConvertTo-Json -Compress
kubectl --context k3d-k8sgpt-lab -n opsdesk-lab-1223 patch configmap opsdesk-notes --type=merge --patch $patch @extra -o name
if($LASTEXITCODE){throw 'Cannot update opsdesk-notes. Check your curator permissions.'}
