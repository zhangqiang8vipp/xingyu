"""Static guard: built-in scripts must only send engine-valid numeric and enum MCP arguments.

The engine strictly validates MCP argument ranges (e.g. ``document_list``/``space_list``
``limit`` 1..50, ``context_pack`` ``token_budget`` 400..8000) and closed enum values (e.g.
``memory_remember`` ``memory_type``/``scope_type``/``source_type``). Scripts that send
out-of-range or unknown literals either raise inside ``mcp_call`` or receive a ``BAD_REQUEST``
text payload and silently degrade, so scan every script's AST instead of relying on mocks.
"""

from __future__ import annotations

import ast
import pathlib
import unittest

SCRIPTS_DIR = pathlib.Path(__file__).resolve().parent

# MCP tool -> {argument: (min, max)} mirrored from engine/internal/mcp validation.
NUMERIC_ARG_RULES: dict[str, dict[str, tuple[int, int]]] = {
    "space_list": {"limit": (1, 50)},
    "document_list": {"limit": (1, 50)},
    "attachment_list": {"limit": (1, 50)},
    "knowledge_health": {"limit": (1, 30)},
    "memory_recall": {"limit": (1, 30)},
    "room_read": {"limit": (1, 50)},
    "conversation_read": {"limit": (1, 50)},
    "conversation_list": {"limit": (1, 100)},
    "conversation_search": {"limit": (1, 50)},
    "notification_manage": {"limit": (1, 200)},
    "template_list": {"limit": (1, 100)},
    "context_pack": {"token_budget": (400, 8000)},
    "knowledge_search": {"top_k": (1, 20), "max_snippet_chars": (200, 4000)},
    "knowledge_check_contradictions": {"top_k": (1, 8)},
}

# MCP tool -> {argument: allowed literal strings} mirrored from engine/internal/mcp validation
# and the agent_memories CHECK constraints.
ENUM_ARG_RULES: dict[str, dict[str, tuple[str, ...]]] = {
    "memory_remember": {
        "memory_type": ("episodic", "semantic", "procedural", "contextual"),
        "scope_type": ("user", "workspace", "space", "task"),
        "source_type": ("user_explicit", "agent_inferred", "document_extract", "task_event"),
    },
}

MCP_CALLABLE_HINTS = ("mcp_call", "call_fn")


def _literal_number(node: ast.AST) -> int | None:
    try:
        value = ast.literal_eval(node)
    except (ValueError, SyntaxError):
        return None
    if isinstance(value, bool):
        return None
    if isinstance(value, int):
        return value
    return None


def _dict_literals(node: ast.AST, env: dict[str, ast.Dict]) -> dict[str, int]:
    """Return literal int entries of a dict node (or a simple name bound to one)."""
    if isinstance(node, ast.Name) and node.id in env:
        node = env[node.id]
    if not isinstance(node, ast.Dict):
        return {}
    out: dict[str, int] = {}
    for key, value in zip(node.keys, node.values):
        if not isinstance(key, ast.Constant) or not isinstance(key.value, str):
            continue
        num = _literal_number(value)
        if num is not None:
            out[key.value] = num
    return out


def _scope_env(body: list[ast.stmt]) -> dict[str, ast.Dict]:
    env: dict[str, ast.Dict] = {}
    for stmt in ast.walk(ast.Module(body=body, type_ignores=[])):
        if isinstance(stmt, ast.Assign) and isinstance(stmt.value, ast.Dict):
            for target in stmt.targets:
                if isinstance(target, ast.Name):
                    env[target.id] = stmt.value
    return env


def find_numeric_arg_violations(source: str, filename: str = "<string>") -> list[str]:
    tree = ast.parse(source, filename=filename)
    env = _scope_env(tree.body)
    violations: list[str] = []
    for node in ast.walk(tree):
        if not isinstance(node, ast.Call):
            continue
        func = node.func
        name = func.id if isinstance(func, ast.Name) else func.attr if isinstance(func, ast.Attribute) else ""
        if not any(hint in name for hint in MCP_CALLABLE_HINTS):
            continue
        if len(node.args) < 4:
            continue
        tool_node, args_node = node.args[2], node.args[3]
        if not isinstance(tool_node, ast.Constant) or not isinstance(tool_node.value, str):
            continue
        rules = NUMERIC_ARG_RULES.get(tool_node.value)
        if not rules:
            continue
        literals = _dict_literals(args_node, env)
        for key, (low, high) in rules.items():
            if key not in literals:
                continue
            value = literals[key]
            if value < low or value > high:
                violations.append(
                    f"{filename}:{node.lineno}: {tool_node.value}.{key}={value} outside {low}..{high}"
                )
    return violations


def _literal_strings(node: ast.AST) -> list[str]:
    """Return every statically known string a value node may evaluate to (both IfExp branches)."""
    if isinstance(node, ast.Constant) and isinstance(node.value, str):
        return [node.value]
    if isinstance(node, ast.IfExp):
        return _literal_strings(node.body) + _literal_strings(node.orelse)
    return []


def _dict_string_literals(node: ast.AST, env: dict[str, ast.Dict]) -> dict[str, list[str]]:
    """Return string literal entries of a dict node (or a simple name bound to one)."""
    if isinstance(node, ast.Name) and node.id in env:
        node = env[node.id]
    if not isinstance(node, ast.Dict):
        return {}
    out: dict[str, list[str]] = {}
    for key, value in zip(node.keys, node.values):
        if not isinstance(key, ast.Constant) or not isinstance(key.value, str):
            continue
        values = _literal_strings(value)
        if values:
            out[key.value] = values
    return out


def find_enum_arg_violations(source: str, filename: str = "<string>") -> list[str]:
    """Flag literal string arguments that fall outside a tool's closed enum whitelist."""
    tree = ast.parse(source, filename=filename)
    env = _scope_env(tree.body)
    violations: list[str] = []
    for node in ast.walk(tree):
        if not isinstance(node, ast.Call):
            continue
        func = node.func
        name = func.id if isinstance(func, ast.Name) else func.attr if isinstance(func, ast.Attribute) else ""
        if not any(hint in name for hint in MCP_CALLABLE_HINTS):
            continue
        if len(node.args) < 4:
            continue
        tool_node, args_node = node.args[2], node.args[3]
        if not isinstance(tool_node, ast.Constant) or not isinstance(tool_node.value, str):
            continue
        rules = ENUM_ARG_RULES.get(tool_node.value)
        if not rules:
            continue
        literals = _dict_string_literals(args_node, env)
        for key, allowed in rules.items():
            for value in literals.get(key, []):
                if value not in allowed:
                    violations.append(
                        f"{filename}:{node.lineno}: {tool_node.value}.{key}={value!r} not in {'|'.join(allowed)}"
                    )
    return violations


class MCPArgLimitGuardTest(unittest.TestCase):
    def test_detects_out_of_range_literal(self) -> None:
        bad = 'import x\nx.call_fn(url, pat, "document_list", {"space_id": s, "limit": 200})\n'
        self.assertEqual(len(find_numeric_arg_violations(bad)), 1)

    def test_detects_out_of_range_variable_dict(self) -> None:
        bad = (
            'def f(url, pat, room):\n'
            '    args = {"query": room, "token_budget": 350}\n'
            '    return _mcp_call(url, pat, "context_pack", args)\n'
        )
        self.assertEqual(len(find_numeric_arg_violations(bad)), 1)

    def test_detects_invalid_enum_literal(self) -> None:
        bad = (
            'x.call_fn(url, pat, "memory_remember", {"scope_type": "project", '
            '"memory_type": "decision", "source_type": "agent"})\n'
        )
        self.assertEqual(len(find_enum_arg_violations(bad)), 3)

    def test_detects_invalid_enum_conditional_branch(self) -> None:
        bad = (
            'x.call_fn(url, pat, "memory_remember", '
            '{"memory_type": "semantic" if adr else "rule"})\n'
        )
        self.assertEqual(len(find_enum_arg_violations(bad)), 1)
        good = (
            'x.call_fn(url, pat, "memory_remember", '
            '{"memory_type": "semantic" if adr else "procedural"})\n'
        )
        self.assertEqual(find_enum_arg_violations(good), [])

    def test_all_scripts_send_in_range_numeric_args(self) -> None:
        offenders: list[str] = []
        for path in sorted(SCRIPTS_DIR.glob("*.py")):
            if path.name.startswith("test_"):
                continue
            source = path.read_text(encoding="utf-8")
            offenders.extend(find_numeric_arg_violations(source, path.name))
            offenders.extend(find_enum_arg_violations(source, path.name))
        self.assertEqual(offenders, [], "invalid MCP literal arguments:\n" + "\n".join(offenders))


if __name__ == "__main__":
    unittest.main()