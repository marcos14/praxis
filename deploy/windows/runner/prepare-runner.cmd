@echo off
rem Prepara um Windows para ser usado como runner do Praxis.
rem Execute como administrador dentro da VM (ex.: \\host.lan\Data\prepare-runner.cmd)
rem e depois salve a imagem com start.ps1 -SaveImage. Pode ser executado mais de uma vez.
rem session-agent.cmd deve estar na mesma pasta (start.ps1 copia os dois para o compartilhamento).
setlocal
set LOG=C:\OEM\runner.log
if not exist C:\OEM mkdir C:\OEM
echo [%date% %time%] inicio >> %LOG%

net session >nul 2>&1
if errorlevel 1 (
  echo Execute este script como administrador.
  echo [%date% %time%] sem privilegio de administrador >> %LOG%
  exit /b 1
)

rem Servidor SSH: canal de comando do controlador.
powershell -NoProfile -ExecutionPolicy Bypass -Command "if ((Get-WindowsCapability -Online -Name 'OpenSSH.Server*').State -ne 'Installed') { Add-WindowsCapability -Online -Name 'OpenSSH.Server~~~~0.0.1.0' }" >> %LOG% 2>&1
sc config sshd start= auto >> %LOG% 2>&1
net start sshd >> %LOG% 2>&1
netsh advfirewall firewall delete rule name="Praxis SSH" >nul 2>&1
netsh advfirewall firewall add rule name="Praxis SSH" dir=in action=allow protocol=TCP localport=22 profile=any >> %LOG% 2>&1

rem Node, Git e as CLIs dos harnesses.
if not exist "%ProgramData%\chocolatey\bin\choco.exe" (
  powershell -NoProfile -ExecutionPolicy Bypass -Command "[Net.ServicePointManager]::SecurityProtocol = 3072; iex ((New-Object Net.WebClient).DownloadString('https://community.chocolatey.org/install.ps1'))" >> %LOG% 2>&1
)
rem O repositorio do Chocolatey as vezes responde 503/504: a instalacao e repetida.
set TRIES=0
:tools
set /a TRIES+=1
"%ProgramData%\chocolatey\bin\choco.exe" install -y --no-progress nodejs-lts git >> %LOG% 2>&1
if exist "%ProgramFiles%\nodejs\node.exe" if exist "%ProgramFiles%\Git\cmd\git.exe" goto tools_ok
if %TRIES% GEQ 5 goto tools_ok
echo Node ou Git ainda nao instalado, tentativa %TRIES% de 5; repetindo em 30 s...
ping -n 31 127.0.0.1 >nul
goto tools
:tools_ok
set "PATH=%PATH%;%ProgramFiles%\nodejs;%ProgramFiles%\Git\cmd"
call npm config set prefix "%ProgramFiles%\nodejs" --location=global >> %LOG% 2>&1
call npm install -g @anthropic-ai/claude-code @openai/codex >> %LOG% 2>&1

rem Python 3 no PATH de todos os usuarios, com Robot Framework e Pillow (automacao de interface)
rem e o driver do Firebird (consulta e aplicacao em banco de teste pelas skills do produto).
"%ProgramData%\chocolatey\bin\choco.exe" install -y --no-progress python312 >> %LOG% 2>&1
call "%ProgramData%\chocolatey\bin\RefreshEnv.cmd" >nul 2>&1
set "PATH=%PATH%;%ProgramFiles%\nodejs;%ProgramFiles%\Git\cmd"
python -m pip install --upgrade --no-warn-script-location robotframework pillow firebird-driver >> %LOG% 2>&1
python -c "import sys, robot, PIL; print(sys.version)" >> %LOG% 2>&1
if errorlevel 1 echo [%date% %time%] Python, robotframework ou pillow indisponivel >> %LOG%

rem Git nao converte fim de linha nem recusa caminhos longos; o patch e calculado no controlador.
git config --system core.autocrlf false >> %LOG% 2>&1
git config --system core.longpaths true >> %LOG% 2>&1
git config --system --replace-all safe.directory * >> %LOG% 2>&1
reg add HKLM\SYSTEM\CurrentControlSet\Control\FileSystem /v LongPathsEnabled /t REG_DWORD /d 1 /f >> %LOG% 2>&1

rem Pasta de trabalho local, fora do antivirus em tempo real.
if not exist C:\w mkdir C:\w
powershell -NoProfile -Command "Add-MpPreference -ExclusionPath 'C:\w'" >> %LOG% 2>&1

rem A VM e descartavel: atualizacao automatica so consome tempo e disco.
reg add HKLM\SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate\AU /v NoAutoUpdate /t REG_DWORD /d 1 /f >> %LOG% 2>&1
rem O navegador tambem se atualiza sozinho e troca de versao no meio de uma etapa: paginas deixam
rem de abrir por minutos. O controlador faz o mesmo em toda VM, para as imagens ja gravadas.
powershell -NoProfile -ExecutionPolicy Bypass -Command "$ErrorActionPreference = 'SilentlyContinue'; Get-ScheduledTask -TaskName 'MicrosoftEdgeUpdate*' | Disable-ScheduledTask | Out-Null; 'edgeupdate', 'edgeupdatem' | ForEach-Object { Stop-Service $_ -Force; Set-Service $_ -StartupType Disabled }; Get-Process MicrosoftEdgeUpdate | Stop-Process -Force" >> %LOG% 2>&1
rem Notificacao do Windows aparece por cima das janelas e atrapalha os testes de tela.
reg add HKLM\SOFTWARE\Policies\Microsoft\Windows\CurrentVersion\PushNotifications /v NoToastApplicationNotification /t REG_DWORD /d 1 /f >> %LOG% 2>&1
powercfg /change standby-timeout-ac 0 >> %LOG% 2>&1
powercfg /change monitor-timeout-ac 0 >> %LOG% 2>&1
powercfg /change standby-timeout-dc 0 >> %LOG% 2>&1
powercfg /change monitor-timeout-dc 0 >> %LOG% 2>&1
powercfg /hibernate off >> %LOG% 2>&1
reg add "HKCU\Control Panel\Desktop" /v ScreenSaveActive /t REG_SZ /d 0 /f >> %LOG% 2>&1

rem Agente de sessao: no logon automatico do usuario da VM, executa na area de trabalho o
rem trabalho que o controlador deixou no compartilhamento (session-agent.cmd, protocolo 1).
rem Uma tarefa anterior que execute o agente (qualquer nome) sai antes: duas rodariam o trabalho duas vezes.
copy /y "%~dp0session-agent.cmd" C:\OEM\session-agent.cmd >> %LOG% 2>&1
if errorlevel 1 (
  echo session-agent.cmd deve estar na mesma pasta deste script.
  echo [%date% %time%] session-agent.cmd ausente >> %LOG%
  exit /b 1
)
powershell -NoProfile -ExecutionPolicy Bypass -Command "$u = (Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon').DefaultUserName; if (-not $u) { $u = $env:USERNAME }; $a = New-ScheduledTaskAction -Execute 'C:\Windows\System32\cmd.exe' -Argument '/c C:\OEM\session-agent.cmd'; $t = New-ScheduledTaskTrigger -AtLogOn -User $u; $p = New-ScheduledTaskPrincipal -UserId $u -LogonType Interactive -RunLevel Highest; $s = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew; Get-ScheduledTask | Where-Object { $_.Actions.Arguments -like '*session-agent.cmd*' } | Unregister-ScheduledTask -Confirm:$false; Register-ScheduledTask -TaskName 'Praxis Sessao' -Action $a -Trigger $t -Principal $p -Settings $s -Force | Out-Null; 'agente de sessao instalado para ' + $u" >> %LOG% 2>&1

rem Sem uma destas ferramentas nenhuma etapa roda: a imagem nao e dada como pronta.
set MISSING=
for %%T in (node git claude codex python robot) do (where %%T >nul 2>&1 || call set "MISSING=%%MISSING%% %%T")
if defined MISSING (
  echo FALTOU INSTALAR:%MISSING%. Veja %LOG% e execute este script de novo.
  echo [%date% %time%] faltou instalar:%MISSING% >> %LOG%
  if exist C:\OEM\runner-ready.txt del C:\OEM\runner-ready.txt
  if exist \\host.lan\Data\ copy /y %LOG% \\host.lan\Data\runner.log >nul 2>&1
  exit /b 1
)

echo [%date% %time%] fim >> %LOG%
echo pronto> C:\OEM\runner-ready.txt
if exist \\host.lan\Data\ copy /y %LOG% \\host.lan\Data\runner.log >nul 2>&1
echo Runner preparado. Log em %LOG%.
