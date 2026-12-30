"""Packets that the connection handles itself: name -> function that reads it.

The connection does something only when the whole packet has been read, so these functions change nothing.
"""

import json

from . import packets
from .wire import WireError


def nothing(r):
    return {}


def login_disconnect(r):
    try:
        return {"reason": json.loads(r.string())}
    except ValueError as e:
        raise WireError(f"reason is not JSON: {e}") from e


def key(r):
    """Only in online mode."""
    r.i64()  # salt
    r.string()  # server
    r.bytes(r.varint())
    r.bool()  # whether to authenticate
    return {}


def setup_compression(r):
    return {"threshold": r.varint()}


def login_finished(r):
    uuid = r.uuid()
    packets.game_profile(r)
    r.uuid()  # session
    return {"uuid": uuid, "options": r.u8()}


def custom_query(r):
    query = r.varint()
    r.string()  # what it is about
    r.rest()  # the question, in a form that only some mods know
    return {"query": query}


def cookie_request(r):
    return {"cookie": r.string()}


def select_known_packs(r):
    r.list(lambda: (r.string(), r.string(), r.string()))
    return {}


def registry_data(r):
    return {"registry": r.string(), "entries": r.list(lambda: (r.string(), r.optional(r.nbt)))}


def code_of_conduct(r):
    r.string()
    return {}


def update_tags(r):
    """All tags of some registries, for example which blocks an axe is good for."""
    def tag():
        return r.string(), frozenset(r.list(r.varint))
    return {"tags": dict(r.list(lambda: (r.string(), dict(r.list(tag)))))}


def keep_alive(r):
    return {"number": r.bytes(8)}


def ping(r):
    return {"number": r.bytes(4)}


def resource_pack_push(r):
    pack = r.uuid()
    r.string(), r.string(), r.bool(), r.optional(r.nbt)  # address, hash, whether it is required, message
    return {"pack": pack}


def transfer(r):
    host, port = r.string(), r.varint()
    r.list(lambda: (r.string(), r.string()))  # for the other server
    return {"host": host, "port": port}


def disconnect(r):
    return {"reason": r.nbt()}


def chunk_batch_finished(r):
    r.varint()  # number of chunks
    return {}


READERS = {
    **{f.__name__: f for f in (
        login_disconnect, key, setup_compression, login_finished, custom_query, cookie_request, select_known_packs,
        registry_data, code_of_conduct, update_tags, keep_alive, ping, resource_pack_push, transfer, disconnect,
        chunk_batch_finished,
    )},
    "finish_configuration": nothing,
    "start_configuration": nothing,
}
