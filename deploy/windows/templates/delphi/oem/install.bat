@echo off
rem Roda uma unica vez, no fim da instalacao do Windows (copiado para C:\OEM).
set LOG=C:\OEM\install.log
echo [%date% %time%] inicio >> %LOG%

rem Fuso horario de Brasilia e energia
tzutil /s "E. South America Standard Time" >> %LOG% 2>&1
powercfg /change standby-timeout-ac 0 >> %LOG% 2>&1
powercfg /change monitor-timeout-ac 0 >> %LOG% 2>&1

rem Chocolatey + ferramentas de apoio (edite a lista de pacotes a vontade)
powershell -NoProfile -ExecutionPolicy Bypass -Command "[Net.ServicePointManager]::SecurityProtocol = 3072; iex ((New-Object Net.WebClient).DownloadString('https://community.chocolatey.org/install.ps1'))" >> %LOG% 2>&1
"%ProgramData%\chocolatey\bin\choco.exe" install -y git 7zip notepadplusplus >> %LOG% 2>&1

rem Instaladores colocados em templates\delphi\oem\instaladores aparecem na Area de Trabalho
if exist C:\OEM\instaladores xcopy /e /i /y C:\OEM\instaladores "C:\Users\Public\Desktop\Instaladores" >> %LOG% 2>&1

echo [%date% %time%] fim >> %LOG%
