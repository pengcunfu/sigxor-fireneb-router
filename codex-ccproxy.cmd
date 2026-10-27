@echo off
codex -c "model_provider='ccproxy'" ^
  -c "model_providers.ccproxy.name='ccproxy'" ^
  -c "model_providers.ccproxy.base_url='http://127.0.0.1:4169/v1'" ^
  -c "model_providers.ccproxy.wire_api='responses'" ^
  -c "model_providers.ccproxy.experimental_bearer_token='ccproxy-local'" ^
  %*
