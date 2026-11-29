$adb = "$env:LOCALAPPDATA\Android\Sdk\platform-tools\adb.exe"
& $adb -s emulator-5554 shell am start -a android.intent.action.VIEW -d "https://example.com/"
Start-Sleep -Seconds 15
& $adb -s emulator-5554 exec-out screencap -p > 'qa/emulator-flows/goal-traffic-browser.png'
& $adb -s emulator-5554 shell input keyevent KEYCODE_HOME
Start-Sleep -Seconds 2
& $adb -s emulator-5554 shell am start -n com.wearless.app/.MainActivity
Start-Sleep -Seconds 3
& $adb -s emulator-5554 exec-out screencap -p > 'qa/emulator-flows/goal-traffic-counters.png'
Write-Host done
