# Ottr Virtual Mic for macOS

An optional Core Audio HAL plug-in under the repository's [MIT license](../../../LICENSE).
It adds an **Ottr Virtual Mic** input and output (48 kHz, stereo Float32). It
does not require BlackHole. It does not translate or capture speech itself:
audio played to its output becomes available to apps recording its input.

On a Mac with the Xcode Command Line Tools, run the following in this directory:

```sh
make
make install
```

This builds `build/OttrVirtualMic.driver` with an ad-hoc signature and installs
it under `/Library/Audio/Plug-Ins/HAL`. Installation requires administrator
access and restarting Core Audio briefly interrupts system audio. If macOS
refuses the service restart, reboot before using the device.

1. Reopen Ottr, or leave and reopen its Virtual Mic page. Select **Ottr Virtual
   Mic** in **Output** and leave the physical microphone as your system input
   so Ottr continues to hear you.
2. In Teams, Zoom, or the browser meeting settings, choose **Ottr Virtual Mic**
   as the meeting microphone and keep your usual speakers/headphones selected.
   Do not make the loopback device your meeting speaker.
3. Use **Test** in Ottr to send audio and check the meeting app's microphone
   meter before starting translation.

Run `make uninstall` to remove the plug-in. Reopen apps after the Core Audio
restart (or reboot if the restart is blocked).

For distribution outside local testing, sign the driver using Developer ID
Application and a secure timestamp, and distribute it in a signed and notarized
package. If using an installer package, use Developer ID Installer for the
package, submit it to Apple for notarization, and staple the ticket. The
source build here does not publish a signed or notarized installer.
