"""nagare: a node editor for Python functions.

Write plain, type-hinted functions; nagare turns each into a node you can
wire up in the browser, run with caching, preview, and export as a script.
"""

from .registry import node

__all__ = ["node"]
__version__ = "0.0.1"
