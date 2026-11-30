@echo off
chcp 65001 >nul
echo 正在配置 ZMF 创作中心后台常驻服务...

schtasks /delete /tn "ZMF_CreationCenter_Web" /f >nul 2>&1

schtasks /create /tn "ZMF_CreationCenter_Web" /tr "cmd.exe /c set \"ZMF_HOME=C:\tmp_zmf\zmf_production_home\" && C:\tmp_zmf\zmf_client_build\zmf.exe web -port 3416 -no-open" /sc onstart /ru "System" /f

schtasks /run /tn "ZMF_CreationCenter_Web"

echo ========================================================
echo 配置完成！
echo ========================================================
