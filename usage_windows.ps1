$ErrorActionPreference='Stop'
[Console]::OutputEncoding=[Text.Encoding]::UTF8
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$type=[Windows.Networking.Connectivity.AttributedNetworkUsage,Windows.Networking.Connectivity,ContentType=WindowsRuntime]
$await=([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {$_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`1'})[0].MakeGenericMethod([System.Collections.Generic.IReadOnlyList`1].MakeGenericType($type))
$states=New-Object Windows.Networking.Connectivity.NetworkUsageStates
$now=[DateTimeOffset]::Now
$apps=@{}
$failed=0
foreach($p in [Windows.Networking.Connectivity.NetworkInformation,Windows.Networking.Connectivity,ContentType=WindowsRuntime]::GetConnectionProfiles()){
 try {
  $op=$p.GetAttributedNetworkUsageAsync($now.AddDays(-30),$now,$states)
  $items=$await.Invoke($null,@($op)).GetAwaiter().GetResult()
  foreach($a in $items){
   $name=($a.AttributionName -split '[\\/]')[-1]
   if(!$name){$name=($a.AttributionId -split '[\\/]')[-1]}
   if(!$name){$name='Other'}
   if(!$apps[$name]){$apps[$name]=[pscustomobject]@{Name=$name;Down=0L;Up=0L}}
   $apps[$name].Down+=$a.BytesReceived
   $apps[$name].Up+=$a.BytesSent
  }
 }catch{$failed++}
}
$top=@($apps.Values | Sort-Object {$_.Down+$_.Up} -Descending | Select-Object -First 10)
ConvertTo-Json -InputObject @{Apps=$top;Failed=$failed} -Depth 3 -Compress