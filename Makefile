BINARY     := rss-digest
PROJECT_DIR := /Users/shin11209003/Desktop/KY/rss
CRON_JOB    := 0 7 * * * cd $(PROJECT_DIR) && ANTHROPIC_API_KEY=$$(cat $(PROJECT_DIR)/.env.key) $(PROJECT_DIR)/$(BINARY) --config $(PROJECT_DIR)/config.yaml >> /tmp/rssdigest.log 2>&1

.PHONY: build run test dry-run install-cron uninstall-cron show-cron clean

build:
	go build -o $(BINARY) .

run: build
	ANTHROPIC_API_KEY=$${ANTHROPIC_API_KEY} ./$(BINARY) --config config.yaml --verbose

dry-run: build
	./$(BINARY) --config config.yaml --dry-run

test:
	go test ./...

install-cron: build
	@if [ ! -f $(PROJECT_DIR)/.env.key ]; then \
		echo "ERROR: 請先建立 .env.key 檔案，內容為你的 ANTHROPIC_API_KEY"; \
		echo "  echo 'sk-ant-...' > $(PROJECT_DIR)/.env.key"; \
		echo "  chmod 600 $(PROJECT_DIR)/.env.key"; \
		exit 1; \
	fi
	@(crontab -l 2>/dev/null | grep -v "$(BINARY)"; echo "$(CRON_JOB)") | crontab -
	@echo "Crontab 已安裝，每天 07:00 執行。"
	@echo "查看：crontab -l"

uninstall-cron:
	@crontab -l 2>/dev/null | grep -v "$(BINARY)" | crontab -
	@echo "Crontab 排程已移除。"

show-cron:
	@crontab -l 2>/dev/null | grep "$(BINARY)" || echo "尚未安裝排程"

clean:
	rm -f $(BINARY)
	rm -f rss.db
	rm -rf output/
