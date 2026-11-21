# Gate de demonstracao da tela ao vivo (TestScreenRealVM): abre uma janela na area de
# trabalho da VM e conta as teclas e os cliques que ela recebe. Nao e teste de produto.
param([int]$Seconds = 300)
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
$script:keys = 0
$script:clicks = 0
$script:typed = ''
$form = New-Object System.Windows.Forms.Form
$form.Text = 'Orquestrador - tela ao vivo'
$form.WindowState = 'Maximized'
$form.TopMost = $true
$form.KeyPreview = $true
$form.BackColor = [System.Drawing.Color]::FromArgb(16, 41, 35)
$form.ForeColor = [System.Drawing.Color]::White
$label = New-Object System.Windows.Forms.Label
$label.Dock = 'Fill'
$label.TextAlign = 'MiddleCenter'
$label.Font = New-Object System.Drawing.Font('Segoe UI', 26)
$form.Controls.Add($label)
$form.Add_KeyDown({ $script:keys++ })
$form.Add_KeyPress({ $script:typed += $_.KeyChar })
$form.Add_MouseDown({ $script:clicks++ })
$label.Add_MouseDown({ $script:clicks++ })
$start = Get-Date
$timer = New-Object System.Windows.Forms.Timer
$timer.Interval = 200
$timer.Add_Tick({
  $left = [int]($Seconds - ((Get-Date) - $start).TotalSeconds)
  $label.Text = "Gate de demonstracao: tela ao vivo`n`nRelogio da VM: " + (Get-Date).ToString('HH:mm:ss.f') +
    "`n`nTeclas recebidas: $script:keys`nCliques recebidos: $script:clicks`nTexto: $script:typed`n`nEncerra em $left s"
  if ($left -le 0) { $timer.Stop(); $form.Close() }
})
$form.Add_Shown({
  $form.Activate()
  $timer.Start()
  [Console]::Out.WriteLine('janela aberta')
  [Console]::Out.Flush()
})
[System.Windows.Forms.Application]::Run($form)
"teclas=$script:keys cliques=$script:clicks texto=[$script:typed]"
