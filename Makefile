MODULES := . flaregin flarelaravel playgrounds/http playgrounds/laravel
# The Laravel playground's tests need a database.
TEST_MODULES := . flaregin flarelaravel playgrounds/http

.PHONY: test lint lint-fix fmt tidy

test:
	@for m in $(TEST_MODULES); do (cd $$m && go test -race -shuffle=on ./...) || exit 1; done

lint:
	@for m in $(MODULES); do (cd $$m && golangci-lint run ./...) || exit 1; done

lint-fix:
	@for m in $(MODULES); do (cd $$m && golangci-lint run --fix ./...) || exit 1; done

fmt:
	@for m in $(MODULES); do (cd $$m && golangci-lint fmt ./...) || exit 1; done

tidy:
	@for m in $(MODULES); do (cd $$m && go mod tidy) || exit 1; done
