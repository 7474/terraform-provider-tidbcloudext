default: fmt lint test generate

build:
	go build -v ./...

install: build
	go install -v ./...

lint:
	golangci-lint run

fmt:
	gofmt -s -w .

# The tests run Terraform against a server that emulates the API. They need
# neither credentials nor network access if TF_ACC_TERRAFORM_PATH is set.
test:
	go test -cover -timeout=10m -parallel=8 ./...

# Generates docs/. Requires Terraform 1.14 or later in the PATH.
generate:
	cd tools; go generate ./...

# Downloads the latest API documents. Review the changes, run the tests to find
# new operations, and run "make generate" afterwards.
update-api:
	go run ./internal/apispec/update

.PHONY: default build install lint fmt test generate update-api
