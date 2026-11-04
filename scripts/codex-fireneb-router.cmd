@echo off
codex -c "model_provider='fireneb-router'" ^
  -c "model_providers.fireneb-router.name='Fireneb Router'" ^
  -c "model_providers.fireneb-router.base_url='http://127.0.0.1:4169/v1'" ^
  -c "model_providers.fireneb-router.wire_api='responses'" ^
  -c "model_providers.fireneb-router.experimental_bearer_token='fireneb-router-local'" ^
  %*
