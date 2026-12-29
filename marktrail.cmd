@echo off
rem Marktrail v3 launcher - runs the Go binary with arguments passed through.
setlocal
set MARKTRAIL_EXE=%~dp0marktrail.exe
if not exist "%MARKTRAIL_EXE%" (
  echo marktrail.exe not found next to marktrail.cmd. Build it with:
  echo   go build -o marktrail.exe ./cmd/marktrail
  exit /b 1
)
"%MARKTRAIL_EXE%" %*
endlocal