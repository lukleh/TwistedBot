from pathlib import Path


def test_server_for_tests_is_only_local():
    """It has no accounts and a public password for RCON."""
    path = Path(__file__).parents[1] / "e2e" / "server.properties"
    assert "server-ip=127.0.0.1" in path.read_text().splitlines()
