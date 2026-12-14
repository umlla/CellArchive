"""桌面应用入口（浏览器模式）：启动后端并自动打开系统浏览器。

用于打包成 exe 分发给同事。不依赖 pywebview / .NET，兼容性最好。

本地开发照旧用 `python -m backend.serve`，不受影响。
"""

from __future__ import annotations

import os
import socket
import sys
import threading
import time
import traceback
import webbrowser
from pathlib import Path

APP_NAME = "CellArchive"


def resource_root() -> Path:
    """打包后的资源根目录。"""
    base = getattr(sys, "_MEIPASS", None)
    if base:
        return Path(base)
    return Path(__file__).resolve().parent.parent


def writable(path: Path) -> bool:
    """能创建目录并写入文件才算可用。"""
    try:
        path.mkdir(parents=True, exist_ok=True)
        probe = path / f".write-test-{os.getpid()}"
        probe.write_text("ok", encoding="utf-8")
        probe.unlink()
        return True
    except OSError:
        return False


def user_data_dir() -> Path:
    """用户数据目录（数据库、备份、配置）。

    依次尝试，第一个真正可写的位置就是数据目录：
    - 环境变量 CELLARCHIVE_HOME
    - Windows: %APPDATA%\\CellArchive，其次 %LOCALAPPDATA%\\CellArchive
    - 程序旁边的 data 目录（便携模式，文件夹被移动时数据跟着走）
    - macOS:   ~/Library/Application Support/CellArchive
    """
    override = os.environ.get("CELLARCHIVE_HOME")
    if override:
        return Path(override).expanduser()

    candidates: list[Path] = []
    if os.name == "nt":
        for env_name in ("APPDATA", "LOCALAPPDATA"):
            root = os.environ.get(env_name)
            if root:
                candidates.append(Path(root) / "CellArchive")
    elif sys.platform == "darwin":
        candidates.append(Path.home() / "Library" / "Application Support" / "CellArchive")
    else:
        base = os.environ.get("XDG_DATA_HOME") or str(Path.home() / ".local" / "share")
        candidates.append(Path(base) / "CellArchive")
    candidates.append(resource_root() / "data")

    for path in candidates:
        if writable(path):
            return path
    raise RuntimeError(
        "找不到可写的数据目录，已尝试：\n" + "\n".join(str(p) for p in candidates)
        + "\n可以设置环境变量 CELLARCHIVE_HOME 指向一个可写文件夹。"
    )


def free_port() -> int:
    """让系统分配空闲端口，避免和已运行的实例冲突。"""
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.bind(("127.0.0.1", 0))
        return int(sock.getsockname()[1])


def wait_until_ready(url: str, timeout: float = 30.0) -> bool:
    """等后端真正能响应再打开浏览器，避免先打开看到连接失败。"""
    import urllib.request

    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(f"{url}/api/healthz", timeout=1.0) as response:
                if response.status == 200:
                    return True
        except Exception:  # noqa: BLE001 - 后端还没起来
            time.sleep(0.15)
    return False


def build_config():
    """桌面模式配置：数据在用户目录，前端资源在打包目录。"""
    from backend.config import Config

    home = user_data_dir()
    home.mkdir(parents=True, exist_ok=True)
    config_file = home / "config.json"

    config = Config.load(config_file) if config_file.exists() else Config.load("/nonexistent")

    config.host = "127.0.0.1"
    config.port = free_port()
    config.open_browser = False
    config.db_path = home / "cell_data.db"
    config.backup_dir = home / "backups"
    config.config_path = config_file

    dist = resource_root() / "frontend" / "dist"
    if not (dist / "index.html").exists():
        fallback = Path(__file__).resolve().parent.parent / "frontend" / "dist"
        if (fallback / "index.html").exists():
            dist = fallback
    config.frontend_dist = dist

    try:
        config.ensure_dirs()
    except OSError:
        # 目录建不出来（权限、只读）时不直接崩溃，交给后面的迁移步骤再报错
        pass
    return config


def adopt_legacy_database(config) -> None:
    """新数据目录还是空的，而程序旁边有旧的 data\\cell_data.db 时，自动搬过来。

    老版本把数据放在程序文件夹里，换成新版后用户不用手动拷贝。
    """
    import shutil

    target = Path(config.db_path)
    if target.exists() and target.stat().st_size > 0:
        return
    if not target.parent.exists():
        return
    for legacy in (resource_root() / "data" / "cell_data.db", Path.cwd() / "data" / "cell_data.db"):
        try:
            if legacy.exists() and legacy.resolve() != target.resolve() and legacy.stat().st_size > 0:
                shutil.copy2(legacy, target)
                for suffix in ("-wal", "-shm"):
                    side = Path(str(legacy) + suffix)
                    if side.exists():
                        shutil.copy2(side, Path(str(target) + suffix))
                return
        except OSError:
            continue


def open_browser_when_ready(url: str, config) -> None:
    """后台等待后端就绪后打开浏览器。"""
    def _open() -> None:
        if wait_until_ready(url):
            try:
                webbrowser.open(url)
            except Exception:  # noqa: BLE001 - 打不开浏览器不应让程序退出
                pass

    threading.Thread(target=_open, daemon=True, name="cellarchive-open-browser").start()


def write_error_log(details: str) -> Path | None:
    """把错误日志写到第一个能写的位置，返回实际路径。"""
    candidates = [
        resource_root(),
        Path(os.environ.get("TEMP") or ""),
        user_data_dir_safe(),
    ]
    for target in candidates:
        if not str(target):
            continue
        try:
            target.mkdir(parents=True, exist_ok=True)
            log_file = target / "desktop-error.log"
            log_file.write_text(details, encoding="utf-8")
            return log_file
        except OSError:
            continue
    return None


def report_error(exc: BaseException) -> None:
    """把启动错误写到日志、弹窗，避免双击后毫无反应。"""
    message = f"{type(exc).__name__}: {exc}"
    details = "".join(traceback.format_exception(type(exc), exc, exc.__traceback__))
    log_file = write_error_log(details)
    where = f"\n\n详细日志：{log_file}" if log_file else ""
    try:
        import ctypes

        ctypes.windll.user32.MessageBoxW(0, f"CellArchive 启动失败：\n\n{message}{where}", "CellArchive", 0x10)
    except Exception:  # noqa: BLE001 - 非 Windows 或弹窗不可用
        print(details, file=sys.stderr)


def user_data_dir_safe() -> Path:
    try:
        return user_data_dir()
    except Exception:  # noqa: BLE001
        return Path(os.environ.get("TEMP") or ".")


def main() -> int:
    # 让 `backend` 包可被导入：
    # - 打包后由 PyInstaller 的引导器处理，无需额外路径
    # - 源码目录直接运行时，desktop.py 在 packaging/ 下，需要把项目根目录加进 sys.path
    if not getattr(sys, "frozen", False):
        project_root = str(Path(__file__).resolve().parent.parent)
        if project_root not in sys.path:
            sys.path.insert(0, project_root)

    try:
        from backend import create_app
        from backend.serve import run_server

        config = build_config()
        adopt_legacy_database(config)
        app = create_app(config)
    except BaseException as exc:  # noqa: BLE001 - 双击启动时给出可见的错误
        report_error(exc)
        return 1

    url = f"http://{config.host}:{config.port}/"
    open_browser_when_ready(url, config)

    try:
        return run_server(app, config)
    except Exception as exc:  # noqa: BLE001 - 把异常写到日志，便于排查
        report_error(exc)
        return 1


if __name__ == "__main__":
    sys.exit(main())
