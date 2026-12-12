"""Run bounded Docker commands against the fixture's local daemon."""

import os
import subprocess

from process import output

LOCAL_DOCKER = "unix:///var/run/docker.sock"


def local_env(env):
    return {key: value for key, value in env.items() if key not in (
        "DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_TLS_VERIFY", "DOCKER_CERT_PATH",
    )}


def docker(*args):
    return output(["docker", f"--host={LOCAL_DOCKER}", *args], env=local_env(os.environ), timeout=90).stdout.decode().strip()


def image_present(reference, env):
    result = subprocess.run(["docker", f"--host={LOCAL_DOCKER}", "image", "inspect", reference],
                            env=local_env(env), timeout=15, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE,
                            text=True, check=False)
    if not result.returncode:
        return True
    if "No such image" in result.stderr or "not found" in result.stderr:
        return False
    raise RuntimeError(f"호스트 Docker({LOCAL_DOCKER}) 이미지 조회 실패 ({reference}, 종료 {result.returncode}). "
                       "데몬 상태와 소켓 접근 권한을 확인하세요.")
