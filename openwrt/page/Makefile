# The web pages as an OpenWrt package. Use ../build.sh: it joins the pages with
# luci/build.sh, puts them in luci/ and gl/ beside this file, and runs this in
# each SDK. gl/ is only there for GL.iNet's release.

include $(TOPDIR)/rules.mk
include ./name

PKG_NAME:=luci-app-$(NAME)
PKG_VERSION:=$(VERSION)
PKG_RELEASE:=$(RELEASE)
PKG_LICENSE:=MIT
PKG_LICENSE_FILES:=LICENSE

include $(INCLUDE_DIR)/package.mk

define Package/$(PKG_NAME)
  SECTION:=luci
  CATEGORY:=LuCI
  TITLE:=Web pages for $(NAME)
  PKGARCH:=all
  # GL.iNet firmware has no LuCI until someone opens it, and there may be no
  # internet to get it. The page in GL's own menu does not need it.
  DEPENDS:=+$(NAME)$(if $(wildcard ./gl),, +luci-base)
endef

define Package/$(PKG_NAME)/description
  Manages USW-Flex-Mini switches from the router's own web pages. An
  independent project, not affiliated with, endorsed by or supported by
  Ubiquiti Inc. UniFi is a trademark of Ubiquiti Inc.
endef

define Build/Prepare
	mkdir -p $(PKG_BUILD_DIR)
endef

define Build/Compile
endef

define Package/$(PKG_NAME)/install
	$(INSTALL_DIR) $(1)/www/luci-static/resources/view/$(NAME) $(1)/usr/share/luci/menu.d
	$(INSTALL_DATA) ./luci/*.js $(1)/www/luci-static/resources/view/$(NAME)/
	$(INSTALL_DATA) ./luci/menu.json $(1)/usr/share/luci/menu.d/$(PKG_NAME).json
ifneq ($(wildcard ./gl),)
	$(INSTALL_DIR) $(1)/www/views $(1)/usr/share/oui/menu.d $(1)/usr/lib/oui-httpd/rpc $(1)/usr/share/gl-validator.d
	gzip -9nc ./gl/view.js >$(1)/www/views/gl-sdk4-ui-$(NAME).common.js.gz
	chmod 644 $(1)/www/views/gl-sdk4-ui-$(NAME).common.js.gz
	$(INSTALL_DATA) ./gl/menu.json $(1)/usr/share/oui/menu.d/$(NAME).json
	$(INSTALL_DATA) ./gl/rpc.lua $(1)/usr/lib/oui-httpd/rpc/$(NAME)
	$(INSTALL_DATA) ./gl/validator.lua $(1)/usr/share/gl-validator.d/$(NAME).lua
endif
endef

# LuCI remembers its menu, and GL's web server keeps the RPC file loaded. Its init
# script's own reload does nothing, as its settings have not changed.
define Package/$(PKG_NAME)/postinst
#!/bin/sh
[ -n "$${IPKG_INSTROOT}" ] && exit 0
[ -x /usr/lib/$(NAME)/keep-package.sh ] && /usr/lib/$(NAME)/keep-package.sh /etc/$(NAME)/pkg $(PKG_NAME)
rm -rf /tmp/luci-indexcache* /tmp/luci-modulecache
[ -x /etc/init.d/rpcd ] && /etc/init.d/rpcd reload
[ -d /usr/lib/oui-httpd/rpc ] && [ -s /var/run/nginx.pid ] && nginx -c /etc/nginx/nginx.conf -s reload
exit 0
endef

define Package/$(PKG_NAME)/postrm
#!/bin/sh
[ -n "$${IPKG_INSTROOT}" ] && exit 0
rm -rf /tmp/luci-indexcache* /tmp/luci-modulecache
[ -d /usr/lib/oui-httpd/rpc ] && [ -s /var/run/nginx.pid ] && nginx -c /etc/nginx/nginx.conf -s reload
[ "$${PKG_UPGRADE}" = 1 ] && exit 0
rm -f /etc/$(NAME)/pkg/$(PKG_NAME).*
exit 0
endef

$(eval $(call BuildPackage,$(PKG_NAME)))
