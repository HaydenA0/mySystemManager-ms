# VM to copy ms and the labels to: any ssh host. Override with:
# make update-vm VM=user@host
VM ?= anasr@192.168.122.26
LABELS := $(HOME)/.config/mysystem

.PHONY: build test update-vm

build:
	go build -o ms .

test:
	go vet ./...
	go test ./...

# Static build, so the VM needs neither Go nor matching libraries. Labels
# removed here are not removed in the VM.
update-vm: test
	CGO_ENABLED=0 go build -o ms .
	ssh $(VM) mkdir -p .config
	scp ms $(VM):
	scp -r $(LABELS) $(VM):.config/
