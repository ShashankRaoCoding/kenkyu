"""Node functions for kenkyu's Flow tests (numpy and matplotlib only)."""

import numpy as np
from matplotlib.figure import Figure


def points(n: int = 50, seed: int = 0) -> np.ndarray:
    """n random points."""
    return np.random.default_rng(seed).normal(size=(n, 2))


def centre(x: np.ndarray) -> np.ndarray:
    """The points less their mean."""
    return x - x.mean(axis=0)


def scatter(x: np.ndarray) -> Figure:
    """A scatter plot."""
    fig = Figure(figsize=(3, 3))
    fig.add_subplot().scatter(x[:, 0], x[:, 1], s=8)
    return fig
