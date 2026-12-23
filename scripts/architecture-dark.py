#!/usr/bin/env python3
"""Write the other versions of docs/assets/architecture-light.svg.

The light English file is the source. The dark one differs only in colour, so
each light colour is swapped for its dark counterpart. The Simplified Chinese
ones (*.zh-CN.svg) differ only in their text, so each label is swapped for its
entry in ZH_CN; a label without one is an error, which keeps the translated
diagram from silently falling behind. With --check, nothing is written and the
exit status is 1 if a generated file is out of date.
"""
import re
import sys
from pathlib import Path

ASSETS = Path(__file__).resolve().parent.parent / "docs" / "assets"
DARK = {
    "#1c2430": "#f8fafc",  # text
    "#566173": "#a9b1bd",  # secondary text
    "#ffffff": "#0b0f17",  # canvas
    "#d5dbe3": "#2a3342",  # canvas border
    "#fbf6f5": "#150f14",  # Vanzik boundary
    "#96302c": "#cf736c",  # Vanzik accent
    "#f4f6f9": "#16202e",  # neutral box
    "#8b95a5": "#6b7482",  # neutral border
    "#fffefe": "#0f141e",  # enforcement point
    "#f6e4e2": "#2a1414",  # server
    "#667080": "#8b93a1",  # traffic arrows
}
CJK_FONTS = '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans CJK SC", "Noto Sans SC"'
ZH_CN = {
    "Vanzik architecture": "Vanzik 架构",
    "Four paths lead from an agent to Vanzik. The MCP gateway and the LLM proxy sit in the traffic path; hooks and the SDK are called by the agent. All four ask one Vanzik server for the decision.":
        "从智能体到 Vanzik 有四条路径。MCP 网关和 LLM 代理位于流量路径中；钩子和 SDK 由智能体调用。四者都向同一个 Vanzik 服务器请求决策。",
    "Vanzik": "Vanzik",
    "In the traffic path": "位于流量路径中",
    "Called by the agent": "由智能体调用",
    "MCP host": "MCP 宿主",
    "Claude Desktop, Cursor, Cline": "Claude Desktop、Cursor、Cline",
    "vanzik-mcp-gateway": "vanzik-mcp-gateway",
    "gates each tools/call": "管控每个 tools/call",
    "LLM client": "LLM 客户端",
    "OpenAI or Anthropic SDK": "OpenAI 或 Anthropic SDK",
    "vanzik-llm-proxy": "vanzik-llm-proxy",
    "gates tool calls in responses": "管控响应中的工具调用",
    "Coding agent": "编程智能体",
    "Claude Code, Cursor, Codex": "Claude Code、Cursor、Codex",
    "vanzik hook": "vanzik hook",
    "runs before tool calls": "在工具调用之前运行",
    "Your code": "你的代码",
    "LangChain, CrewAI, custom": "LangChain、CrewAI、自定义",
    "Python, TypeScript SDK": "Python、TypeScript SDK",
    "guard.check(), opt-in": "guard.check()，需主动接入",
    "MCP servers": "MCP 服务器",
    "get allowed calls only": "只收到获准的调用",
    "LLM provider": "LLM 提供商",
    "OpenAI, Anthropic": "OpenAI、Anthropic",
    "The agent runs the tool itself,": "检查之后，",
    "after the check.": "由智能体自行运行工具。",
    "check, decision": "检查，决策",
    "Vanzik server": "Vanzik 服务器",
    "policy, approvals, audit log": "策略、审批、审计日志",
    "Approver": "审批人",
    "dashboard, CLI or API": "仪表盘、CLI 或 API",
}


def swap(match):
    colour = match.group(0).lower()
    if colour not in DARK:
        sys.exit(f"architecture-light.svg uses {colour}, which has no dark colour in {Path(__file__).name}")
    return DARK[colour]


def darken(svg):
    return re.sub(r"#[0-9a-fA-F]{6}\b", swap, svg)


def translate(svg):
    def label(match):
        text = match.group(2)
        if text not in ZH_CN:
            sys.exit(f"architecture-light.svg has the label {text!r}, which has no translation in {Path(__file__).name}")
        return match.group(1) + ZH_CN[text] + match.group(3)

    svg = re.sub(r"(<(?:text|title|desc)\b[^>]*>)([^<]+)(</)", label, svg)
    # A viewer without a CJK font in the Latin stack falls back to these.
    return svg.replace("sans-serif;", CJK_FONTS + ", sans-serif;")


source = (ASSETS / "architecture-light.svg").read_text(encoding="utf-8")
generated = re.sub(r"  <!--.*?-->\n", "  <!-- Generated from architecture-light.svg by scripts/architecture-dark.py -->\n", source, count=1)
outputs = {
    "architecture-dark.svg": darken(generated),
    "architecture-light.zh-CN.svg": translate(generated),
    "architecture-dark.zh-CN.svg": darken(translate(generated)),
}

for name, svg in outputs.items():
    target = ASSETS / name
    if "--check" not in sys.argv[1:]:
        target.write_text(svg, encoding="utf-8", newline="\n")
    elif not target.exists() or target.read_text(encoding="utf-8") != svg:
        sys.exit(f"docs/assets/{name} is out of date: run python scripts/architecture-dark.py")
