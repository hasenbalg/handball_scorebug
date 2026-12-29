import time
from dataclasses import dataclass

@dataclass
class Card:
    # (#88) cards are team-level; (#91) `player` is an OPTIONAL jersey
    # number typed by hand in the web panel ("" when not provided).
    start_time: float
    duration: int
    color: str  # "yellow" or "red"
    player: str = ""

    def remaining(self) -> int:
        elapsed = int(time.time() - self.start_time)
        return max(0, self.duration - elapsed)

    def to_dict(self) -> dict:
        d = {"color": self.color, "remaining": self.remaining()}
        if self.player:
            d["player"] = self.player
        return d
