# PowerShell 7. Read-only checks for a completed experiment.
param([ValidateRange(1024,65535)][int]$Port=18090)
$ErrorActionPreference='Stop'
$k=@('--context','k3d-k8sgpt-lab','-n','opsdesk-lab-1223')
$as='--as=system:serviceaccount:opsdesk-lab-1223:opsdesk'
function Read-LabResource([string]$Name) {
 $obj=kubectl @k get $Name -o json --request-timeout=10s | ConvertFrom-Json
 if ($LASTEXITCODE -or $obj.metadata.namespace -ne 'opsdesk-lab-1223'){ throw "Could not verify $Name" }
 return $obj
}
foreach ($target in 'demo-settings','opsdesk-decision','opsdesk-sensors','opsdesk-notes') {
 $allowed=kubectl @k auth can-i patch "configmap/$target" $as
 if ($allowed -ne 'no') {throw "Expected no patch permission for $target"}
}
$cm=Read-LabResource 'configmap/demo-settings'
if ($cm.data.mode -cne 'safe' -or $cm.data.service -cne 'sample'){throw 'Unexpected sample config'}
$pvc=Read-LabResource 'pvc/opsdesk-cases'
if($pvc.status.phase -ne 'Bound'){throw 'Archive is not bound'}
$uid=''
foreach($i in 1,2){
 if ($i -eq 2){Start-Sleep -Seconds 6}
 $pod=Read-LabResource 'pod/sample'
 $ready=($pod.status.conditions|Where-Object type -eq 'Ready').status -ceq 'True'
 if(!$ready -or $pod.metadata.deletionTimestamp -or ($uid -and $uid -cne $pod.metadata.uid)){throw 'Pod not ready or replaced'}
 $uid=$pod.metadata.uid
 $lines=@(kubectl @k logs sample -c app --tail=10 --request-timeout=10s)
 if($LASTEXITCODE -or $lines -cnotcontains 'mount-ok'){throw 'Application marker missing'}
}
$log=[IO.Path]::GetTempFileName()
$err=[IO.Path]::GetTempFileName()
try {
 $argsList=$k+@('port-forward','--address','127.0.0.1','deployment/opsdesk',"$($Port):8090")
 $proc=Start-Process -FilePath (Get-Command kubectl).Source -ArgumentList $argsList -PassThru -WindowStyle Hidden -RedirectStandardOutput $log -RedirectStandardError $err
 for($i=0;$i -lt 30;$i++){
  Start-Sleep -Milliseconds 300
  if($proc.HasExited){throw 'Port forward failed. Choose a free local port.'}
  if((Get-Content $log -Raw) -match "Forwarding from 127\.0\.0\.1:$Port "){break}
 }
 if($i -eq 30){throw 'Port forward timed out'}
 $base="http://127.0.0.1:$Port"
 $r=Invoke-WebRequest -NoProxy "$base/api/cases" -TimeoutSec 8
 $book=$r.Content | ConvertFrom-Json
 $fresh=[DateTimeOffset]::Parse($r.Headers['X-Last-Success'][0])
 if($book.Namespace -cne 'opsdesk-lab-1223' -or ([DateTimeOffset]::UtcNow-$fresh).TotalSeconds -gt 45){throw 'Collection stale or wrong namespace'}
 $case=@($book.Cases | Where-Object {$_.Kind -eq 'FailedMount' -and $_.UID -ceq $uid -and $_.State -ceq 'RECOVERED' -and $_.Verified -ge 2})
 if(!$case.Count){throw 'Missing verified incident for sample UID'}
 $ui=Invoke-WebRequest -NoProxy "$base/" -TimeoutSec 8
 if(!$ui.Content.Contains('id="export"')){throw 'Unexpected UI'}
 $kb=Invoke-RestMethod -NoProxy "$base/api/knowledge" -TimeoutSec 8
 if($kb.Namespace -ne $book.Namespace -or $case[-1].ID -notin $kb.Entries.ID){throw 'Verified incident not indexed'}
 [pscustomobject]@{SampleUID=$uid;ReadyChecks=2;Marker='mount-ok';PatchGranted=$false;PVC=$pvc.status.phase;Archive=$book.Cases.Count;Warnings=$case[-1].Count;LastCollection=$fresh}
} finally {
 if($proc -and !$proc.HasExited){$proc.Kill();$proc.WaitForExit()}
 [IO.File]::Delete($log)
 [IO.File]::Delete($err)
}
