"""Prints the packets and at the end how many there were."""

from collections import Counter

from twistedbot import logbot, packets
from twistedbot.wire import Reader

log = logbot.getlogger("-")

SHOWN_BYTES = 20
SHOWN_TEXT = 200

# Names of packets, optionally with the state and the direction before them. These make the most noise:
# move_entity_pos move_entity_pos_rot move_entity_rot rotate_head set_entity_motion set_entity_data set_time
# level_chunk_with_light client_tick_end move_player_pos move_player_pos_rot
ignore_packets = []
filter_packets = []

statistics = {"CLIENT": Counter(), "SERVER": Counter()}
DIRECTIONS = {"CLIENT": "serverbound", "SERVER": "clientbound"}


def format_body(state, source, name, body):
    if state == "play" and source == "SERVER" and name in packets.CLIENTBOUND:
        try:
            fields = packets.CLIENTBOUND[name](Reader(body))
            return "\n".join(f"  {key}: {shorten(str(value))}" for key, value in fields.items())
        except Exception as e:
            return f"  cannot decode: {e!r}"
    if not body:
        return "  no body"
    return f"  {len(body)} bytes: {body[:SHOWN_BYTES].hex(' ')}{' ...' if len(body) > SHOWN_BYTES else ''}"


def shorten(text):
    return text if len(text) <= SHOWN_TEXT else f"{text[:SHOWN_TEXT]}... ({len(text)} characters)"


def process_packet(source, state, name, packet_id, body):
    """Called for every packet. The source is CLIENT or SERVER, depending on who sent it."""
    full_name = f"{state}/{DIRECTIONS[source]}/{name}"
    statistics[source][full_name] += 1
    names = {name, f"{DIRECTIONS[source]}/{name}", full_name}
    if names & set(ignore_packets) or (filter_packets and not names & set(filter_packets)):
        return
    log.msg(f"id {packet_id} {state} {name}\n{format_body(state, source, name, body)}", header=source)


def finish():
    """Called when the proxy is about to exit."""
    log.msg("STATISTICS")
    for source, counts in statistics.items():
        log.msg(f"from {source}")
        for name, count in counts.most_common():
            log.msg(f"\t{count}\t{name}")
        log.msg(f"TOTAL: {counts.total()} packets")
