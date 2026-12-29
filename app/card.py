import time
from dataclasses import dataclass

@dataclass
class Card:
    # (#88) cards are team-level: jersey numbers cannot be provided.
    start_time: float
    duration: int
    color: str  # "yellow" or "red"

    def remaining(self) -> int:
        elapsed = int(time.time() - self.start_time)
        return max(0, self.duration - elapsed)

    def to_dict(self) -> dict:
        return {
            "color": self.color,
            "remaining": self.remaining()
        }
