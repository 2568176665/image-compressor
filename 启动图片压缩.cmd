@echo off
setlocal
chcp 65001 >nul
pushd "%~dp0" || exit /b 1
if not exist "dist\image_compressor\image_compressor.exe" (
    echo 正在准备图片压缩工具，首次启动可能需要一点时间…
    go run ./tools/build
    if errorlevel 1 (
        echo 未能生成程序，请保留上面的错误信息。
        pause
        popd
        exit /b 1
    )
)
start "" "%CD%\dist\image_compressor\image_compressor.exe"
popd
