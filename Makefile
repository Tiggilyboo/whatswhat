.PHONY: unit race ui

unit:
	go test ./...

race:
	go test -race ./...

ui:
	xvfb-run -a go test -tags=gtk_ui ./...
