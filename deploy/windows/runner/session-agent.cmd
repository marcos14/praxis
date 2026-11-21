@echo off
rem Orchestrator session agent, protocol 1.
rem prepare-runner.cmd installs it as a logon task of the VM user (interactive session,
rem highest privileges). It waits for the share and runs the job that the controller left
rem there for this boot (session.cmd). The job, the adapter and the stage scripts arrive on
rem every boot; this file only finds the job and reports the protocol, so changes to the
rem platform do not require a new image. Without a job (an instance opened by a person to
rem prepare an image), it ends at once. The log is read by the controller's SSH diagnostic.
setlocal
set ORCH_SESSION_PROTOCOL=1
set S=\\host.lan\Data
set LOG=C:\OEM\session-agent.log
title Orquestrador
>>%LOG% echo [%date% %time%] protocolo %ORCH_SESSION_PROTOCOL%: inicio, usuario %USERNAME%, sessao %SESSIONNAME%
for /l %%i in (1,1,60) do (
  dir %S% >nul 2>&1 && goto share
  ping -n 3 127.0.0.1 >nul
)
>>%LOG% echo [%date% %time%] compartilhamento %S% inacessivel; encerrado
exit /b 0
:share
if not exist %S%\session.cmd (
  >>%LOG% echo [%date% %time%] sem trabalho no compartilhamento; encerrado
  exit /b 0
)
rem "Ready" marker: the controller learns that the image has the agent and which protocol.
>%S%\session.ready echo %ORCH_SESSION_PROTOCOL%
>>%LOG% echo [%date% %time%] trabalho assumido
call %S%\session.cmd
>>%LOG% echo [%date% %time%] trabalho encerrado com codigo %ERRORLEVEL%
