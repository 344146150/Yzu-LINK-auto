@echo off
setlocal
cd /d "%~dp0"
where go >nul 2>&1 || (echo Install Go 1.25.5 and add it to PATH. & pause & exit /b 1)
set "GOTOOLCHAIN=local"
set "GOOS=windows"
set "GOARCH=amd64"
set "CGO_ENABLED=0"
go version
go test -mod=vendor -buildvcs=false . || goto fail
go build -mod=vendor -buildvcs=false -trimpath -ldflags="-H windowsgui -s -w" -o "dist\CampusLink-0.9.20.exe" . || goto fail
echo Built dist\CampusLink-0.9.20.exe
pause
exit /b 0
:fail
echo Tests or build failed. Read the message above.
pause
exit /b 1
