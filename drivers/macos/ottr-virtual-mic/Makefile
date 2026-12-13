CC = clang
DRIVER = build/OttrVirtualMic.driver
CONTENTS = $(DRIVER)/Contents
HAL_DIR = /Library/Audio/Plug-Ins/HAL
INSTALLED = $(HAL_DIR)/OttrVirtualMic.driver
SIGN_IDENTITY ?= -

.PHONY: all install uninstall clean
all: $(CONTENTS)/MacOS/OttrVirtualMic

$(CONTENTS)/MacOS/OttrVirtualMic: OttrVirtualMic.c Info.plist Makefile
	mkdir -p "$(CONTENTS)/MacOS"
	cp Info.plist "$(CONTENTS)/Info.plist"
	$(CC) $(CPPFLAGS) $(CFLAGS) -std=c11 -O2 -Wall -Wextra -fvisibility=hidden -bundle \
	    -framework CoreAudio -framework CoreFoundation $(LDFLAGS) -o "$@" OttrVirtualMic.c
	codesign --force --sign "$(SIGN_IDENTITY)" "$(DRIVER)"

install: all
	sudo install -d -o root -g wheel "$(HAL_DIR)"
	sudo ditto "$(DRIVER)" "$(INSTALLED)"
	sudo chown -R root:wheel "$(INSTALLED)"
	sudo launchctl kickstart -k system/com.apple.audio.coreaudiod || sudo killall coreaudiod

uninstall:
	sudo rm -rf "$(INSTALLED)"
	sudo launchctl kickstart -k system/com.apple.audio.coreaudiod || sudo killall coreaudiod

clean:
	rm -rf build
