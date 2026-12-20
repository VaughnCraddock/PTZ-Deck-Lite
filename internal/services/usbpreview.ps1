# This worker runs only while the selected USB camera has preview viewers.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
trap { [Console]::Error.WriteLine($_.Exception.Message); exit 1 }
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$tasks = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
    $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1
}
$operation = $tasks | Where-Object { $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`1' }
$action = $tasks | Where-Object { $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncAction' }
function Await-Operation($op, [type]$resultType) {
    $task = $operation.MakeGenericMethod($resultType).Invoke($null, @($op))
    $task.Wait()
    return ,$task.Result
}
function Await-Action($op) {
    $task = $action.Invoke($null, @($op))
    $task.Wait()
}

$prefix = '\\?\' + $env:PTZ_USB_PREVIEW_DEVICE.Replace('\','#') + '#'
$groupType = [Windows.Media.Capture.Frames.MediaFrameSourceGroup,Windows.Media.Capture,ContentType=WindowsRuntime]
$listType = [System.Collections.Generic.IReadOnlyList[int]].GetGenericTypeDefinition().MakeGenericType($groupType)
$groups = Await-Operation ($groupType::FindAllAsync()) $listType
$info = $null
foreach ($group in $groups) {
    foreach ($item in $group.SourceInfos) {
        if ($item.SourceKind -eq 'Color' -and $item.DeviceInformation -and
            $item.DeviceInformation.Id.StartsWith($prefix, [StringComparison]::OrdinalIgnoreCase)) {
            $info = $item
            if ($info.MediaStreamType -eq 'VideoPreview') { break }
        }
    }
    if ($info) { break }
}
if (!$info) { throw 'Selected USB camera has no available color video source.' }

$options = [Windows.Media.Capture.MediaCaptureInitializationSettings,Windows.Media.Capture,ContentType=WindowsRuntime]::new()
$options.SourceGroup = $group
$options.StreamingCaptureMode = 'Video'
$options.MemoryPreference = 'Cpu'
$options.SharingMode = 'SharedReadOnly'
$capture = [Windows.Media.Capture.MediaCapture,Windows.Media.Capture,ContentType=WindowsRuntime]::new()
Await-Action ($capture.InitializeAsync($options))
$sourceType = [Windows.Media.Capture.Frames.MediaFrameSource,Windows.Media.Capture,ContentType=WindowsRuntime]
$mapType = [System.Collections.Generic.IReadOnlyDictionary[string,int]].GetGenericTypeDefinition().MakeGenericType([string], $sourceType)
$source = $mapType.GetProperty('Item').GetValue($capture.FrameSources, @($info.Id))
if (!$source) { throw 'Camera has no color video source.' }
$readerType = [Windows.Media.Capture.Frames.MediaFrameReader,Windows.Media.Capture,ContentType=WindowsRuntime]
$reader = Await-Operation ($capture.CreateFrameReaderAsync($source, ([Windows.Media.MediaProperties.MediaEncodingSubtypes,Windows.Media.MediaProperties,ContentType=WindowsRuntime]::Bgra8))) $readerType
$started = Await-Operation ($reader.StartAsync()) ([Windows.Media.Capture.Frames.MediaFrameReaderStartStatus,Windows.Media.Capture,ContentType=WindowsRuntime])
if ($started -ne 'Success') { throw "Camera capture failed ($started)." }
$encoderType = [Windows.Graphics.Imaging.BitmapEncoder,Windows.Graphics.Imaging,ContentType=WindowsRuntime]
$output = [Console]::OpenStandardOutput()
while ($true) {
    Start-Sleep -Milliseconds 80
    $frame = $reader.TryAcquireLatestFrame()
    if (!$frame) { continue }
    try {
        $bitmap = $frame.VideoMediaFrame.SoftwareBitmap
        if (!$bitmap) { continue }
        $stream = [Windows.Storage.Streams.InMemoryRandomAccessStream,Windows.Storage.Streams,ContentType=WindowsRuntime]::new()
        try {
            $encoder = Await-Operation ($encoderType::CreateAsync($encoderType::JpegEncoderId, $stream)) $encoderType
            $encoder.SetSoftwareBitmap($bitmap)
            if ($bitmap.PixelWidth -gt 960) {
                $encoder.BitmapTransform.ScaledWidth = 960
                $encoder.BitmapTransform.ScaledHeight = [uint32]($bitmap.PixelHeight * 960 / $bitmap.PixelWidth)
            }
            Await-Action ($encoder.FlushAsync())
            $header = [Text.Encoding]::ASCII.GetBytes("--ptz`r`nContent-Type: image/jpeg`r`nContent-Length: $($stream.Size)`r`n`r`n")
            $output.Write($header, 0, $header.Length)
            $stream.Seek(0)
            $inputStream = [System.IO.WindowsRuntimeStreamExtensions]::AsStreamForRead($stream)
            try { $inputStream.CopyTo($output) } finally { $inputStream.Dispose() }
            $output.WriteByte(13)
            $output.WriteByte(10)
            $output.Flush()
        } finally { $stream.Dispose(); $bitmap.Dispose() }
    } finally { $frame.Dispose() }
}
