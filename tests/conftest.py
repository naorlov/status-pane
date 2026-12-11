import pytest


@pytest.fixture(autouse=True)
def pane_pastes_requests_unset(monkeypatch):
    # Run from a Claude that a pane started, the tests would inherit its PITWALL_PANE_PASTES_REQUESTS.
    monkeypatch.delenv("PITWALL_PANE_PASTES_REQUESTS", raising=False)
