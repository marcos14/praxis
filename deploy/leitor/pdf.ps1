# pdf.ps1: the pages of a PDF as images, with the PDF reader Windows already has (decision 115).
# Only -Arquivo: answers "paginas=N". With -Pasta, -Nome, -De and -Ate: writes one PNG per page
# ("imagem=<file>") and, when Windows has a text recognizer, the approximate text of those pages
# ("texto=<file>"), which serves to find a passage, not to quote it.
param(
  [Parameter(Mandatory = $true)][string]$Arquivo,
  [string]$Pasta = '',
  [string]$Nome = 'documento',
  [int]$De = 0,
  [int]$Ate = 0,
  [int]$Largura = 1300
)
$ErrorActionPreference = 'Stop'
try {
  Add-Type -AssemblyName System.Runtime.WindowsRuntime
  $null = [Windows.Storage.StorageFile, Windows.Storage, ContentType = WindowsRuntime]
  $null = [Windows.Data.Pdf.PdfDocument, Windows.Data.Pdf, ContentType = WindowsRuntime]
  $null = [Windows.Data.Pdf.PdfPageRenderOptions, Windows.Data.Pdf, ContentType = WindowsRuntime]
  $null = [Windows.Storage.Streams.InMemoryRandomAccessStream, Windows.Storage.Streams, ContentType = WindowsRuntime]
  $methods = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 }
  $asResult = $methods | Where-Object { $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`1' } | Select-Object -First 1
  $asAction = $methods | Where-Object { $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncAction' } | Select-Object -First 1
  function Result($operation, [Type]$type) {
    $task = $asResult.MakeGenericMethod($type).Invoke($null, @($operation))
    if (-not $task.Wait(120000)) { throw 'o leitor de PDF do Windows nao respondeu' }
    $task.Result
  }
  function Done($action) {
    $task = $asAction.Invoke($null, @($action))
    if (-not $task.Wait(120000)) { throw 'o leitor de PDF do Windows nao respondeu' }
  }
  $file = Result ([Windows.Storage.StorageFile]::GetFileFromPathAsync((Resolve-Path -LiteralPath $Arquivo).Path)) ([Windows.Storage.StorageFile])
  $doc = Result ([Windows.Data.Pdf.PdfDocument]::LoadFromFileAsync($file)) ([Windows.Data.Pdf.PdfDocument])
  Write-Output ("paginas=" + $doc.PageCount)
  if ($De -lt 1 -or $Pasta -eq '') { exit 0 }
  if ($Ate -gt $doc.PageCount) { $Ate = [int]$doc.PageCount }
  New-Item -ItemType Directory -Force -Path $Pasta | Out-Null

  # The text recognizer is optional: without it the images are still the document.
  $engine = $null
  try {
    $null = [Windows.Media.Ocr.OcrEngine, Windows.Foundation, ContentType = WindowsRuntime]
    $null = [Windows.Graphics.Imaging.BitmapDecoder, Windows.Graphics, ContentType = WindowsRuntime]
    $null = [Windows.Globalization.Language, Windows.Globalization, ContentType = WindowsRuntime]
    foreach ($tag in 'pt-BR', 'pt-PT') {
      if (-not $engine) { try { $engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromLanguage((New-Object Windows.Globalization.Language $tag)) } catch {} }
    }
    if (-not $engine) { $engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromUserProfileLanguages() }
  } catch { $engine = $null }
  $text = New-Object System.Text.StringBuilder

  for ($n = $De; $n -le $Ate; $n++) {
    $page = $doc.GetPage($n - 1)
    $options = New-Object Windows.Data.Pdf.PdfPageRenderOptions
    $options.DestinationWidth = [uint32]$Largura
    $stream = New-Object Windows.Storage.Streams.InMemoryRandomAccessStream
    Done ($page.RenderToStreamAsync($stream, $options))
    $target = Join-Path $Pasta ('{0}-p{1:D3}.png' -f $Nome, $n)
    $reader = [System.IO.WindowsRuntimeStreamExtensions]::AsStreamForRead($stream.GetInputStreamAt(0))
    $out = [System.IO.File]::Create($target)
    $reader.CopyTo($out)
    $out.Close()
    Write-Output ("imagem=" + $target)
    if ($engine) {
      try {
        $decoder = Result ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($stream)) ([Windows.Graphics.Imaging.BitmapDecoder])
        $bitmap = Result ($decoder.GetSoftwareBitmapAsync()) ([Windows.Graphics.Imaging.SoftwareBitmap])
        $seen = Result ($engine.RecognizeAsync($bitmap)) ([Windows.Media.Ocr.OcrResult])
        [void]$text.AppendLine("==== PAGINA $n ====")
        foreach ($line in $seen.Lines) { [void]$text.AppendLine($line.Text) }
        [void]$text.AppendLine('')
      } catch { $engine = $null }
    }
    $page.Dispose()
    $stream.Dispose()
  }
  if ($text.Length -gt 0) {
    $where = Join-Path $Pasta ('{0}-texto-p{1:D3}-{2:D3}.txt' -f $Nome, $De, $Ate)
    [System.IO.File]::WriteAllText($where, $text.ToString(), (New-Object System.Text.UTF8Encoding $false))
    Write-Output ("texto=" + $where)
  }
} catch {
  [Console]::Error.WriteLine($_.Exception.Message)
  exit 1
}
