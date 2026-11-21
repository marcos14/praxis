@echo off
rem Roda uma unica vez, no fim da instalacao do Windows (copiado para C:\OEM).
set LOG=C:\OEM\install.log
echo [%date% %time%] inicio >> %LOG%

rem Fuso horario de Brasilia
tzutil /s "E. South America Standard Time" >> %LOG% 2>&1

rem Nao suspender nem desligar a tela
powercfg /change standby-timeout-ac 0 >> %LOG% 2>&1
powercfg /change monitor-timeout-ac 0 >> %LOG% 2>&1

echo [%date% %time%] fim >> %LOG%
