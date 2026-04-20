.PHONY: binary install uninstall

binary:
	go build -o uprox .

install: binary
	install -d /opt/uprox
	install -d /etc/uprox
	install -m 755 uprox /opt/uprox/uprox
	install -m 644 config.yaml /etc/uprox/config.yaml
	install -m 644 uprox.service /etc/systemd/system/
	systemctl daemon-reload
	systemctl enable --now uprox

uninstall:
	systemctl disable --now uprox || true
	rm -f /etc/systemd/system/uprox.service
	rm -f /opt/uprox/uprox
	rm -f /etc/uprox/config.yaml
	systemctl daemon-reload