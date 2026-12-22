"""Container-only benchmark selection, shared by the entrypoint and verifier."""

import os
from typing import NamedTuple


class Benchmark(NamedTuple):
    entrypoint: str
    script: str
    commands: tuple[str, ...]


BENCHMARKS = {
    "tsec": Benchmark(
        entrypoint="/norns/benchmark/entrypoint_for_tsec.py",
        script="/norns/benchmark/benchmark_for_tsec.py",
        commands=("norns-tsec", "norns-redteam"),
    ),
}


def selected_benchmark() -> str:
    name = os.environ.get("IS_BENCHMARK", "").strip()
    if name and name not in BENCHMARKS:
        raise ValueError(
            f"unsupported IS_BENCHMARK={name!r}; leave empty for nornsd "
            f"or choose: {', '.join(BENCHMARKS)}"
        )
    return name
