@echo off
rem robo: testes de navegacao em programas Windows (Robot Framework + uirobot).
rem O orquestrador entrega esta pasta a cada boot da VM e a poe no PATH. Ajuda: robo ajuda
setlocal
set "PYTHONIOENCODING=utf-8"
set "PYTHONUTF8=1"
set "PYTHONDONTWRITEBYTECODE=1"
python "%~dp0robo.py" %*
exit /b %ERRORLEVEL%
