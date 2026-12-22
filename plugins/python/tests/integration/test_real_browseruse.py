"""Real browser-use / Playwright integration tests.

Drives a real Playwright Chromium browser through ``GuardedPage`` and
asserts every gated method routes through ``/v1/check``. The framework
is real; only the Vanzik server is mocked.

Tests that open a page carry ``@pytest.mark.playwright`` as well as
``@pytest.mark.integration``, so a CI job that cannot download Chromium
runs the rest with ``-m "integration and not playwright"``. The CI
integration-tests job runs ``playwright install --with-deps chromium``
before invoking pytest.
"""

from __future__ import annotations

import asyncio
import importlib.metadata
import json
import sys
from pathlib import Path

import pytest

from ..conftest import import_or_skip

# The pyproject extra enforces the version ranges.
browser_use = import_or_skip("browser_use")
playwright = import_or_skip("playwright")
playwright_async_api = import_or_skip("playwright.async_api")

from vanzik import Guard  # noqa: E402
from vanzik.adapters.browseruse import (  # noqa: E402
    GuardedBrowser,
    GuardedPage,
)

from .conftest import allow, deny  # noqa: E402


pytestmark = pytest.mark.integration


# A tiny static page served via a data: URL so we don't need a webserver.
# The form has two fields and an evaluate-able JS context, which is all
# the gated methods need. data: URLs are RFC-7595 valid for navigation.
_DATA_URL = (
    "data:text/html,"
    "<html><body>"
    "<form>"
    "<input id='email' name='email'/>"
    "<input id='password' name='password' type='password'/>"
    "<button id='submit' type='button'>Go</button>"
    "</form>"
    "<script>window.VANZIK_TEST = 42;</script>"
    "</body></html>"
)


# ---------------------------------------------------------------------------
# Fixtures — boot Playwright once per test for isolation. Slower than
# session-scoped, but stops cross-test page state from leaking.
# ---------------------------------------------------------------------------


@pytest.fixture()
def real_page():
    """Yield a real Playwright Page driven from a sync wrapper.

    Playwright's primary API is async; we adapt to a per-test event loop
    so the integration tests stay synchronous from pytest's perspective.
    Returns a tuple ``(page, run)`` where ``run(coro)`` schedules a
    coroutine on the same loop as the page.
    """
    from playwright.async_api import async_playwright

    loop = asyncio.new_event_loop()
    pw = loop.run_until_complete(async_playwright().start())
    try:
        browser = loop.run_until_complete(pw.chromium.launch(headless=True))
        context = loop.run_until_complete(browser.new_context())
        page = loop.run_until_complete(context.new_page())

        def run(coro):
            return loop.run_until_complete(coro)

        try:
            yield page, run
        finally:
            run(page.close())
            run(context.close())
            run(browser.close())
    finally:
        loop.run_until_complete(pw.stop())
        loop.close()


# ---------------------------------------------------------------------------
# Full flow — goto, evaluate, click on a real page.
# ---------------------------------------------------------------------------


@pytest.mark.playwright
class TestRealBrowserUseFullFlow:
    def test_real_browser_use_full_navigation_flow(self, integration_mock, real_page):
        """Navigate to a real page, evaluate JS, click a button.

        Each gated method must consult ``/v1/check`` exactly once.
        """
        integration_mock.set_default_check(allow())
        page, run = real_page

        guard = Guard(integration_mock.base_url, agent_id="bu-int")
        gp = GuardedPage(page, guard)

        run(gp.goto(_DATA_URL))
        result = run(gp.evaluate("window.VANZIK_TEST"))
        assert result == 42
        run(gp.click("#submit"))

        bodies = [
            json.loads(r["body"]) for r in integration_mock.requests_to("/v1/check")
        ]
        assert len(bodies) == 3
        assert bodies[0]["action"] == "goto"
        # evaluate routes through scope=browser; click routes through browser too.
        assert all(b["scope"] == "browser" for b in bodies)


@pytest.mark.playwright
class TestRealBrowserUseFormInput:
    def test_real_browser_use_form_fill_routes_through_data_scope(
        self, integration_mock, real_page
    ):
        """``GuardedPage.fill`` routes through the ``data`` scope so PII
        rules can fire independently of broader navigation rules.
        """
        integration_mock.set_default_check(allow())
        page, run = real_page
        guard = Guard(integration_mock.base_url, agent_id="bu-int-fill")
        gp = GuardedPage(page, guard)

        run(gp.goto(_DATA_URL))
        run(gp.fill("#password", "hunter2-shortvalue"))

        bodies = [
            json.loads(r["body"]) for r in integration_mock.requests_to("/v1/check")
        ]
        # First check is the goto (browser scope); second is the fill (data scope).
        assert bodies[0]["scope"] == "browser"
        assert bodies[1]["scope"] == "data"
        # The literal short value is allowed through (no redaction trigger),
        # but the meta carries the field name for operator-side rules.
        assert bodies[1]["meta"]["field"] == "#password"


class TestRealBrowserUseFormInputRedaction:
    def test_long_value_replaced_with_length_marker(self, integration_mock):
        """Long values must be replaced with ``<redacted; len=N>`` BEFORE
        the request body leaves the SDK — the engine never sees the raw value.
        """
        # No real page needed: redaction happens in check_form_input.
        integration_mock.set_default_check(allow())
        guard = Guard(integration_mock.base_url, agent_id="bu-int-redact")
        gb = GuardedBrowser(guard=guard)

        long_value = "x" * 500  # > 256-char threshold
        gb.check_form_input("https://example.com", "essay", long_value)

        body = json.loads(integration_mock.requests_to("/v1/check")[-1]["body"])
        assert body["scope"] == "data"
        assert body["command"] == f"<redacted; len={len(long_value)}>"
        assert long_value not in body["command"]


@pytest.mark.playwright
class TestRealBrowserUseOwnPage:
    """The page browser-use itself hands out, not one Playwright opened.

    It is a Playwright page in browser-use 0.4 and 0.5 and browser-use's own
    type in 0.11, which has ``goto`` and ``evaluate`` but not ``click`` or
    ``fill``. ``goto`` and ``evaluate`` are therefore what every supported
    release has to run through the gate.
    """

    def test_own_page_is_gated(self, integration_mock, monkeypatch):
        monkeypatch.setenv("ANONYMIZED_TELEMETRY", "false")
        from browser_use import BrowserSession
        from playwright.async_api import async_playwright

        guard = Guard(integration_mock.base_url, agent_id="bu-int-own-page")

        async def title(page):
            return await page.evaluate("() => document.title")

        async def scenario():
            async with async_playwright() as pw:
                chromium = pw.chromium.executable_path
            session = BrowserSession(
                headless=True,
                executable_path=chromium,
                user_data_dir=None,
                chromium_sandbox=False,
                enable_default_extensions=False,  # downloads them
            )
            await session.start()
            try:
                page = await session.get_current_page()
                gp = GuardedPage(page, guard)

                integration_mock.set_default_check(deny(reason="rule:no-browsing"))
                before = await title(page)
                with pytest.raises(PermissionError):
                    await gp.goto("data:text/html,<title>visited</title>")
                with pytest.raises(PermissionError):
                    await gp.evaluate("() => { document.title = 'changed' }")
                assert await title(page) == before

                integration_mock.set_default_check(allow())
                await gp.goto("data:text/html,<title>visited</title>")
                for _ in range(50):  # 0.11's goto returns before the page loads
                    if await title(page) == "visited":
                        break
                    await asyncio.sleep(0.1)
                assert await gp.evaluate("() => document.title") == "visited"
            finally:
                await session.kill()

        asyncio.run(asyncio.wait_for(scenario(), timeout=90))
        actions = [
            json.loads(r["body"])["action"]
            for r in integration_mock.requests_to("/v1/check")
        ]
        assert actions == ["goto", "evaluate", "goto", "evaluate"]


class TestRealBrowserUseMCPClient:
    """browser-use's own MCP client, with the MCP SDK the extra resolves.

    browser-use imports fine with MCP SDK 2.x and only fails here, when it
    reads a tool's schema, which is why the extra requires ``mcp<2``.
    """

    # browser-use 0.4 has no MCP client, so there these tests are not collected.
    # Decided by version: a later release without the client is broken and fails.
    __test__ = not importlib.metadata.version("browser-use").startswith("0.4.")

    def test_registers_and_calls_an_mcp_tool(self, monkeypatch):
        monkeypatch.setenv("ANONYMIZED_TELEMETRY", "false")
        from browser_use.mcp.client import MCPClient

        stub = Path(__file__).with_name("_mcp_stub_server.py")

        async def scenario():
            client = MCPClient("stub", sys.executable, [str(stub)])
            await client.connect()
            try:
                if hasattr(client, "register_to_tools"):
                    from browser_use import Tools

                    tools = Tools()
                    await client.register_to_tools(tools)
                else:  # 0.5, where Tools is called Controller
                    from browser_use import Controller

                    tools = Controller()
                    await client.register_to_controller(tools)
                echo = tools.registry.registry.actions["echo"]
                return await echo.function(params=echo.param_model(message="hi"))
            finally:
                await client.disconnect()

        result = asyncio.run(asyncio.wait_for(scenario(), timeout=60))
        assert "echoed: hi" in str(result)


@pytest.mark.playwright
class TestRealBrowserUseEvaluateGated:
    def test_real_browser_use_evaluate_gated(self, integration_mock, real_page):
        integration_mock.set_default_check(allow())
        page, run = real_page
        guard = Guard(integration_mock.base_url, agent_id="bu-int-eval")
        gp = GuardedPage(page, guard)

        run(gp.goto(_DATA_URL))
        result = run(gp.evaluate("1 + 2"))
        assert result == 3
        assert len(integration_mock.requests_to("/v1/check")) == 2


@pytest.mark.playwright
class TestRealBrowserUseDeny:
    def test_real_browser_use_goto_denied_raises(self, integration_mock, real_page):
        """A DENY on goto must raise PermissionError BEFORE Playwright runs."""
        integration_mock.set_default_check(deny(reason="rule:no-extern"))
        page, run = real_page
        guard = Guard(integration_mock.base_url, agent_id="bu-int-deny")
        gp = GuardedPage(page, guard)

        with pytest.raises(PermissionError) as ei:
            run(gp.goto("https://blocked.example.com"))
        assert "denied" in str(ei.value).lower()


@pytest.mark.playwright
class TestRealBrowserUseAllowlist:
    def test_real_browser_use_arbitrary_method_blocked(self, integration_mock, real_page):
        """``screenshot`` is NOT in the GuardedPage gated set; calling it
        must AttributeError rather than silently fall through.
        """
        integration_mock.set_default_check(allow())
        page, _ = real_page
        guard = Guard(integration_mock.base_url, agent_id="bu-int-allow")
        gp = GuardedPage(page, guard)

        with pytest.raises(AttributeError) as ei:
            _ = gp.screenshot
        # The adapter should mention security or bypass in the message.
        msg = str(ei.value).lower()
        assert "bypass" in msg or "blocks" in msg or "not in" in msg or "security" in msg

    def test_url_property_passes_through(self, integration_mock, real_page):
        """``url`` is on the read-only allowlist — it must pass through."""
        integration_mock.set_default_check(allow())
        page, run = real_page
        guard = Guard(integration_mock.base_url, agent_id="bu-int-allow")
        gp = GuardedPage(page, guard)

        run(gp.goto(_DATA_URL))
        before = len(integration_mock.requests_to("/v1/check"))
        _ = gp.url
        after = len(integration_mock.requests_to("/v1/check"))
        assert before == after
