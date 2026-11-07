; The fixture is installed by the e2e while other Alma.exe processes of the
; same user may run (a real Alma, other tests): electron-builder's default
; check closes every Alma.exe of the user by image name. Nothing of the
; fixture runs at its first install, so skip the check.
!macro customCheckAppRunning
!macroend
