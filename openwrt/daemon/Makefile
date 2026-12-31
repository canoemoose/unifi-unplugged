# The daemon as an OpenWrt package. Use ../build.sh: it builds the program with
# Go, puts it in bin/ beside this file, and runs this in each SDK. Both releases
# get the same file.

include $(TOPDIR)/rules.mk
include ./name

PKG_NAME:=$(NAME)
PKG_VERSION:=$(VERSION)
PKG_RELEASE:=$(RELEASE)
PKG_LICENSE:=MIT
PKG_LICENSE_FILES:=LICENSE

include $(INCLUDE_DIR)/package.mk

# The program is already stripped, and OpenWrt's tools must not change it.
STRIP:=:
RSTRIP:=:

define Package/$(PKG_NAME)
  SECTION:=net
  PKGARCH:=$(ARCHITECTURE)
  CATEGORY:=Network
  TITLE:=Lightweight controller for UniFi switches
  # nftables is not named, because firmware based on 21.02 has iptables instead.
  # OpenWrt's own firewall brings the one it uses.
  DEPENDS:=+uci +uclient-fetch +ca-bundle
endef

define Package/$(PKG_NAME)/description
  Adopts and configures USW-Flex-Mini switches from the router, with no
  internet. An independent project, not affiliated with, endorsed by or
  supported by Ubiquiti Inc. UniFi is a trademark of Ubiquiti Inc.
endef

define Package/$(PKG_NAME)/conffiles
/etc/config/$(ID)
endef

define Build/Prepare
	mkdir -p $(PKG_BUILD_DIR)
	$(CP) ./files $(PKG_BUILD_DIR)/
	$(SED) 's/@NAME@/$(NAME)/g; s/@ID@/$(ID)/g' $(PKG_BUILD_DIR)/files/*
endef

define Build/Compile
endef

F:=$(PKG_BUILD_DIR)/files

define Package/$(PKG_NAME)/install
	$(INSTALL_DIR) $(1)/usr/sbin $(1)/usr/lib/$(NAME) $(1)/etc/init.d $(1)/etc/config \
		$(1)/lib/upgrade/keep.d $(1)/usr/libexec/rpcd $(1)/usr/share/rpcd/acl.d $(1)/usr/share/licenses/$(NAME)
	$(INSTALL_BIN) ./bin/daemon $(1)/usr/sbin/$(NAME)
	$(LN) $(NAME) $(1)/usr/sbin/$(ID)
	$(INSTALL_BIN) $(F)/watchdog.sh $(F)/keep-package.sh $(1)/usr/lib/$(NAME)/
	$(INSTALL_BIN) $(F)/init $(1)/etc/init.d/$(NAME)
	$(INSTALL_CONF) $(F)/config $(1)/etc/config/$(ID)
	$(INSTALL_DATA) $(F)/keep.d $(1)/lib/upgrade/keep.d/$(NAME)
	$(INSTALL_BIN) $(F)/rpcd $(1)/usr/libexec/rpcd/$(ID)
	$(INSTALL_DATA) $(F)/acl.json $(1)/usr/share/rpcd/acl.d/$(NAME).json
	$(INSTALL_DATA) ./LICENSE ./THIRD_PARTY_NOTICES.md $(1)/usr/share/licenses/$(NAME)/
endef

define Package/$(PKG_NAME)/postinst
#!/bin/sh
[ -n "$${IPKG_INSTROOT}" ] && exit 0
/usr/lib/$(NAME)/keep-package.sh /etc/$(NAME)/pkg $(NAME)
# The new default settings, left beside edited ones. The program knows the
# default of anything that is missing, so nobody has to merge them.
rm -f /etc/config/$(ID)-opkg /etc/config/$(ID).apk-new
# The pages reach the program through rpcd. GL.iNet firmware leaves it off until
# LuCI is installed.
if [ -x /etc/init.d/rpcd ]; then
	/etc/init.d/rpcd enabled || /etc/init.d/rpcd enable
	if pidof rpcd >/dev/null; then /etc/init.d/rpcd reload; else /etc/init.d/rpcd start; fi
fi
exit 0
endef

define Package/$(PKG_NAME)/prerm
#!/bin/sh
[ -n "$${IPKG_INSTROOT}" ] && exit 0
[ "$${PKG_UPGRADE}" = 1 ] && exit 0
if grep -qs '"adopted": true' /etc/$(NAME)/devices.json; then
	echo "Warning: some switches are still adopted. They keep working with their"
	echo "last settings. Their keys stay in /etc/$(NAME), so installing this again"
	echo "manages them again. Without the keys each one needs a factory reset."
fi
exit 0
endef

define Package/$(PKG_NAME)/postrm
#!/bin/sh
[ -n "$${IPKG_INSTROOT}" ] && exit 0
[ "$${PKG_UPGRADE}" = 1 ] && exit 0
rm -rf /etc/$(NAME)/pkg
rmdir /etc/$(NAME) 2>/dev/null
# opkg leaves the folder behind.
rmdir /usr/lib/$(NAME) 2>/dev/null
[ -x /etc/init.d/rpcd ] && /etc/init.d/rpcd reload
exit 0
endef

$(eval $(call BuildPackage,$(PKG_NAME)))
