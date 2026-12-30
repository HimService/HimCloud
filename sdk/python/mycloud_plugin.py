#!/usr/bin/env python3
"""MyCloud Panel 官方零依賴 Python 插件 SDK（NDJSON JSON-RPC 2.0 over stdio）。

快速範例：
    from mycloud_plugin import MyCloudPlugin

    app = MyCloudPlugin(version="1.0.0")

    @app.on_event
    def handle_event(ev):
        app.log("info", f"收到事件: {ev['topic']}", {"resource_id": ev.get("resource_id")})

    @app.on_action("hello")
    def handle_hello(req):
        return {"ok": True, "message": "Hello from Python!"}

    if __name__ == "__main__":
        app.run()
"""

import json
import queue
import sys
import threading
from typing import Any, Callable, Dict, Optional


class MyCloudPlugin:
    """封裝 MyCloud Panel 插件與 Host 的雙向 JSON-RPC 2.0 通訊。"""

    def __init__(self, version: str = "1.0.0") -> None:
        self.version = version
        self.config: Dict[str, Any] = {}
        self._event_handler: Optional[Callable[[Dict[str, Any]], Any]] = None
        self._actions: Dict[str, Callable[[Dict[str, Any]], Dict[str, Any]]] = {}
        self._intercepts: Dict[str, Callable[[Dict[str, Any]], Dict[str, Any]]] = {}
        self._schedules: Dict[str, Callable[[Dict[str, Any]], Any]] = {}
        self._webhooks: Dict[str, Callable[[Dict[str, Any]], Dict[str, Any]]] = {}
        self._write_lock = threading.Lock()
        self._resp_lock = threading.Lock()
        self._pending: Dict[str, "queue.Queue[Dict[str, Any]]"] = {}
        self._next_id = 0

    def on_event(self, fn: Callable[[Dict[str, Any]], Any]):
        self._event_handler = fn
        return fn

    def on_action(self, action_id: str):
        def decorator(fn: Callable[[Dict[str, Any]], Dict[str, Any]]):
            self._actions[action_id] = fn
            return fn
        return decorator

    def on_intercept(self, hook: str):
        def decorator(fn: Callable[[Dict[str, Any]], Dict[str, Any]]):
            self._intercepts[hook] = fn
            return fn
        return decorator

    def on_schedule(self, schedule_id: str):
        def decorator(fn: Callable[[Dict[str, Any]], Any]):
            self._schedules[schedule_id] = fn
            return fn
        return decorator

    def on_webhook(self, hook_name: str):
        def decorator(fn: Callable[[Dict[str, Any]], Dict[str, Any]]):
            self._webhooks[hook_name] = fn
            return fn
        return decorator

    # --- Host API ---

    def log(self, level: str, message: str, fields: Optional[Dict[str, Any]] = None) -> Any:
        return self.call_host("host.log", {"level": level, "message": message, "fields": fields or {}})

    def kv_set(self, key: str, value: Any) -> Any:
        return self.call_host("host.kv.set", {"key": key, "value": value})

    def kv_get(self, key: str) -> Dict[str, Any]:
        return self.call_host("host.kv.get", {"key": key})

    def file_get_download_url(self, file_id: str) -> Dict[str, Any]:
        return self.call_host("host.file.get_download_url", {"file_id": file_id})

    def file_add_tag(self, file_id: str, user_id: str, tag: str, color: str = "#3b82f6") -> Any:
        return self.call_host("host.file.add_tag", {"file_id": file_id, "user_id": user_id, "tag": tag, "color": color})

    def file_index_text(self, file_id: str, content: str) -> Any:
        return self.call_host("host.file.index_text", {"file_id": file_id, "content": content})

    def notify(self, title: str, message: str, email: str = "", user_id: str = "") -> Any:
        return self.call_host("host.notify", {"title": title, "message": message, "email": email, "user_id": user_id})

    def http_fetch(self, url: str, method: str = "GET", headers: Optional[Dict[str, str]] = None, body: str = "") -> Dict[str, Any]:
        return self.call_host("host.http.fetch", {"method": method, "url": url, "headers": headers or {}, "body": body})

    def call_host(self, method: str, params: Dict[str, Any], timeout: float = 10.0) -> Any:
        with self._resp_lock:
            self._next_id += 1
            req_id = f"py-{self._next_id}"
            q: "queue.Queue[Dict[str, Any]]" = queue.Queue(maxsize=1)
            self._pending[req_id] = q
        try:
            self._write({"jsonrpc": "2.0", "id": req_id, "method": method, "params": params})
            resp = q.get(timeout=timeout)
            if "error" in resp and resp["error"]:
                raise RuntimeError(f"Host RPC error: {resp['error']}")
            return resp.get("result")
        finally:
            with self._resp_lock:
                self._pending.pop(req_id, None)

    def run(self) -> None:
        for raw in sys.stdin:
            line = raw.strip()
            if not line:
                continue
            try:
                msg = json.loads(line)
            except json.JSONDecodeError:
                continue
            if not msg.get("method") and msg.get("id"):
                with self._resp_lock:
                    q = self._pending.get(msg["id"])
                if q:
                    q.put(msg)
                continue
            threading.Thread(target=self._dispatch, args=(msg,), daemon=True).start()

    def _dispatch(self, msg: Dict[str, Any]) -> None:
        req_id = msg.get("id", "")
        method = msg.get("method", "")
        params = msg.get("params") or {}
        try:
            if method == "plugin.init":
                if isinstance(params.get("config"), dict):
                    self.config = params["config"]
                res: Any = {"ready": True, "version": self.version}
            elif method == "plugin.ping":
                res = {"pong": True}
            elif method == "plugin.config_update":
                if isinstance(params.get("config"), dict):
                    self.config = params["config"]
                res = {"ok": True}
            elif method == "event.dispatch":
                if self._event_handler:
                    self._event_handler(params)
                res = {"handled": True}
            elif method == "action.invoke":
                fn = self._actions.get(params.get("action_id", ""))
                if not fn:
                    raise KeyError(f"未註冊動作: {params.get('action_id')}")
                res = fn(params)
            elif method == "hook.intercept":
                fn = self._intercepts.get(params.get("hook", ""))
                res = fn(params) if fn else {"allow": True}
            elif method == "schedule.trigger":
                fn = self._schedules.get(params.get("schedule_id", ""))
                if fn:
                    fn(params)
                res = {"ok": True}
            elif method == "webhook.receive":
                fn = self._webhooks.get(params.get("hook", "")) or self._webhooks.get("*")
                if not fn:
                    raise KeyError(f"未註冊 Webhook: {params.get('hook')}")
                res = fn(params)
            elif method == "plugin.shutdown":
                if req_id:
                    self._write({"jsonrpc": "2.0", "id": req_id, "result": {"ok": True}})
                sys.exit(0)
            else:
                raise KeyError(f"不支援的方法: {method}")

            if req_id:
                self._write({"jsonrpc": "2.0", "id": req_id, "result": res})
        except Exception as exc:
            if req_id:
                self._write({"jsonrpc": "2.0", "id": req_id, "error": {"code": -32603, "message": str(exc)}})

    def _write(self, obj: Dict[str, Any]) -> None:
        line = json.dumps(obj, ensure_ascii=False) + "\n"
        with self._write_lock:
            sys.stdout.write(line)
            sys.stdout.flush()
