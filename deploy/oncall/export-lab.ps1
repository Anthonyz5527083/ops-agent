# Save a local read-only report from a running loopback port-forward.
[CmdletBinding()]
param(
 [Parameter(Mandatory)][ValidatePattern('\.html$')][string]$OutFile,
 [ValidateRange(1024,65535)][int]$Port=18090
)
$ErrorActionPreference='Stop'
$uri="http://127.0.0.1:$Port/api/cases"
$r=Invoke-WebRequest $uri -NoProxy -MaximumRedirection 0 -TimeoutSec 8
$ts=[DateTimeOffset]::Parse($r.Headers['X-Last-Success'][0])
if ([Math]::Abs(([DateTimeOffset]::UtcNow-$ts).TotalSeconds) -gt 45){throw 'Collection clock is stale'}
$book=$r.Content|ConvertFrom-Json
if($book.Namespace -cne 'opsdesk-lab-1223'){throw 'Unexpected namespace'}
$records=@(foreach($c in $book.Cases){
 $source=if($c.UID){'Kubernetes'}elseif($c.Key.EndsWith('/true')){'模拟信号'}else{'外部读数'}
 [ordered]@{
  ID=$c.ID;Kind=$c.Kind;Target=$c.Target;Node=$c.Node;UID=$c.UID;State=$c.State
  Finding=$c.Finding;Next=$c.Next;First=$c.First;Last=$c.Last;Count=$c.Count
  History=$c.History;Verified=$c.Verified;Source=$source
 }
})
$safe=[ordered]@{Namespace=$book.Namespace;Cases=$records}
$json=$safe|ConvertTo-Json -Depth 8 -Compress -EscapeHandling EscapeHtml
foreach($c in $book.Cases){
 if($c.Plan -and $json.Contains($c.Plan)){throw 'Unexpected private field'}
}
$template=[IO.File]::ReadAllText((Resolve-Path "$PSScriptRoot/../../cmd/oncall/index.html"))
if(!$template.Contains('<!-- SNAPSHOT -->')){throw 'Template marker missing'}
$meta='<meta http-equiv="Content-Security-Policy" content="default-src ''none''; style-src ''unsafe-inline''; script-src ''unsafe-inline''; connect-src ''none''; base-uri ''none''; form-action ''none''">'
$html=$template.Replace('<!-- SNAPSHOT -->','<script type="application/json" id="snapshot">'+$json+'</script>').Replace('<title>',$meta+'<title>')
$html=$html.Replace('离线快照 · 无集群连接','离线快照 · '+$ts.ToString('u'))
$html=[regex]::Replace($html,"(?s)  if\(!snapshot&&c\.State==='PENDING'&&c\.Plan\)\{.*?\n  \}\r?\n  const h=",'  const h=')
$html=[regex]::Replace($html,'(?s)async function sync\(\).*?else sync\(\);','replay(JSON.parse(snapshot.textContent));')
if($html -match 'fetch\(|c\.Plan|decide\.ps1|<script src='){throw 'Unexpected live controls'}
$dest=$ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutFile)
$bytes=[Text.UTF8Encoding]::new($false).GetBytes($html)
$file=[IO.File]::Open($dest,[IO.FileMode]::CreateNew,[IO.FileAccess]::Write)
try{$file.Write($bytes,0,$bytes.Length)}finally{$file.Dispose()}
[pscustomobject]@{File=$dest;Cases=$records.Count;Collected=$ts}
