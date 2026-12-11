BINARY  := tcpee
CMD     := ./cmd/tcpee
TAGS    := netgo osusergo static_build kvformat
LDFLAGS := -s -w

.PHONY: build
build:
	CGO_ENABLED=0 go build -mod=vendor -trimpath \
		-tags '$(TAGS)' \
		-ldflags '$(LDFLAGS)' \
		-o $(BINARY) $(CMD)

.PHONY: install
install:
	CGO_ENABLED=0 go install -mod=vendor -trimpath \
		-tags '$(TAGS)' \
		-ldflags '$(LDFLAGS)' \
		$(CMD)
