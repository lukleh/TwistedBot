import signal

from conftest import BOT, FLOOR, HOST, PORT, join, wait_until
from delay import SlowConnection


def test_bot_reconnects(arena, commander):
    """The connection breaks, there is nobody to connect to for a while, and then the bot is back and follows."""
    connection = SlowConnection(HOST, PORT, 0)
    bot = join(arena, port=connection.port)
    try:
        commander.say("follow")
        wait_until(lambda: arena.distance(0.5, -8.5) < 3.5, what="the bot comes to the commander")
        connection.close()
        wait_until(lambda: BOT not in arena.players())
        bot.wait_for("connection failed")
        connection = SlowConnection(HOST, PORT, 0, connection.port)
        wait_until(lambda: BOT in arena.players(), what="the bot connected again")
        arena(f"tp {commander.name} ~10.5 {FLOOR} 8.5")
        wait_until(lambda: arena.distance(10.5, 8.5) < 3.5, what="the bot comes to the commander again")
        bot.process.send_signal(signal.SIGINT)
        assert bot.process.wait(10) == 0
    finally:
        print(bot.log)
        bot.stop()
        connection.close()
        wait_until(lambda: BOT not in arena.players(), what="the bot left")
