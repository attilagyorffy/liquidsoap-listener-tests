.PHONY: test unit audio up run down logs

# Start the radio, run the broadcast tests, always tear down, keep the result.
test: up
	@status=0; $(MAKE) run || status=$$?; $(MAKE) down; exit $$status

# Fast tests without the radio. Needs Go and ffmpeg on this machine.
unit:
	go test ./listener ./pipeline/...

audio:
	bash tests/testdata/generate-test-audio.sh

up: audio
	docker compose up -d --build --wait

run:
	docker compose run --rm --build test-runner

down:
	docker compose down -v

logs:
	docker compose logs -f
