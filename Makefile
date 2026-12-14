# VM to copy ms and the labels to: any ssh host. Override with:
# make update-vm VM=user@host
VM ?= anasr@192.168.122.26
LABELS := $(HOME)/.config/mysystem
# Trust a VM's SSH key on first connection without asking. A changed key is
# still refused; install-vm forgets the old one first.
SSH_OPTS := -o StrictHostKeyChecking=accept-new

.PHONY: build test update-vm install-vm copy-vm

build:
	go build -o ms .

test:
	go vet ./...
	go test ./...

# Copy to the usual VM, $(VM).
update-vm: test copy-vm

# Copy to a VM given by its user and the end of its IP, asked for. Its old
# SSH key is forgotten first: a VM restored from a snapshot or reinstalled
# gets a new one, and SSH would refuse to connect.
install-vm: test
	@printf 'VM user [%s]: ' "$(USER)"; read user; user=$${user:-$(USER)}; \
	printf 'VM IP: 192.168.122.'; read n; \
	case "$$n" in ''|*[!0-9]*) echo "not a number: '$$n'"; exit 1;; esac; \
	echo "forgetting the old SSH key of 192.168.122.$$n"; \
	ssh-keygen -R "192.168.122.$$n" >/dev/null 2>&1; \
	$(MAKE) --no-print-directory copy-vm VM="$$user@192.168.122.$$n"

# Static build, so the VM needs neither Go nor matching libraries. Labels
# removed here are not removed in the VM.
copy-vm:
	CGO_ENABLED=0 go build -o ms .
	ssh $(SSH_OPTS) $(VM) mkdir -p .config
	scp $(SSH_OPTS) ms $(VM):
	scp $(SSH_OPTS) -r $(LABELS) $(VM):.config/
