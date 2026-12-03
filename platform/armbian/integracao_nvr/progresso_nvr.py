"""Produtor opcional de progresso em thread, integrado pelo mantenedor do NVR."""
import datetime as dt
import json
import os
from pathlib import Path
import tempfile
import threading


class ProgressHeartbeat:
    """provider retorna [{'pid': int, 'age': segundos_desde_ultimo_avanco_real}]."""

    def __init__(self, path, provider):
        self.path = Path(path)
        self.provider = provider
        self.stopping = threading.Event()
        self.thread = threading.Thread(target=self.run, daemon=True)

    def publish(self):
        payload = {'time': dt.datetime.now(dt.timezone.utc).isoformat(),
                   'supervisor': os.getpid(), 'recorders': self.provider()}
        fd, name = tempfile.mkstemp(prefix='.progresso-', dir=self.path.parent)
        try:
            with os.fdopen(fd, 'w') as output:
                json.dump(payload, output)
            os.replace(name, self.path)
        finally:
            if os.path.exists(name):
                os.unlink(name)

    def run(self):
        while not self.stopping.is_set():
            self.publish()
            self.stopping.wait(5)

    def start(self):
        self.thread.start()

    def stop(self):
        self.stopping.set()
        self.thread.join(timeout=10)
