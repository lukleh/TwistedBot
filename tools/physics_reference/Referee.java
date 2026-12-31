import java.io.PrintWriter;
import java.lang.reflect.Field;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicReference;

import com.mojang.authlib.GameProfile;
import net.minecraft.core.BlockPos;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.resources.Identifier;
import net.minecraft.server.MinecraftServer;
import net.minecraft.server.level.ServerLevel;
import net.minecraft.world.damagesource.DamageSource;
import net.minecraft.world.entity.ai.attributes.Attributes;
import net.minecraft.world.entity.player.Player;
import net.minecraft.world.level.GameType;
import net.minecraft.world.level.Level;
import net.minecraft.world.level.block.Block;

/**
 * Moves a real player by the official code through given blocks with given keys and writes where it gets.
 * Run through run.py, never by hand.
 *
 * Input, one command in a line: "A seed" a new empty arena, "B x y z state" a block, "P name value" an attribute,
 * "S x y z" the player starts here, "V x y z" its velocity changes, as after a hit, "K x z jump sneak sprint" one
 * tick with these keys. The direction is the one in the world, because the player looks to the south.
 * Output: "A", and for each tick "T x y z vx vy vz onGround", "W x y z state" for each block that changed after it.
 */
public class Referee {
    /** UPDATE_CLIENTS | UPDATE_KNOWN_SHAPE | UPDATE_SUPPRESS_DROPS: the blocks stay as they are given. */
    static final int NO_UPDATES = 2 | 16 | 32;

    /** A player without a connection. It is not hurt, because a dead one does not move. */
    static class Walker extends Player {
        Walker(Level level) {
            super(level, new GameProfile(UUID.randomUUID(), "referee"));
        }

        @Override
        public GameType gameMode() {
            return GameType.SURVIVAL;
        }

        @Override
        public boolean isClientAuthoritative() {
            return false;
        }

        @Override
        public boolean isEffectiveAi() {
            return true;
        }

        @Override
        public boolean hurtServer(ServerLevel level, DamageSource source, float amount) {
            return false;
        }
    }

    /** The server does not hand itself out, so it is taken from what its thread runs. Null when it is not there yet. */
    static MinecraftServer findServer() throws Exception {
        boolean isRunning = false;
        for (Thread thread : Thread.getAllStackTraces().keySet()) {
            if (!thread.getName().equals("Server thread")) {
                continue;
            }
            isRunning = true;
            Object task = valueOf(valueOf(thread, Thread.class.getDeclaredField("holder")), "task");
            for (Field field : task.getClass().getDeclaredFields()) {
                if (valueOf(task, field) instanceof AtomicReference<?> r && r.get() instanceof MinecraftServer server) {
                    return server;
                }
            }
        }
        if (!isRunning) {
            fail("the server did not start");
        }
        return null;
    }

    /** At once, because the server waits for its own thread when it is asked to end, and that one may be busy. */
    static void fail(String why) {
        System.out.println(why);
        System.out.flush();
        Runtime.getRuntime().halt(1);
    }

    /** Whoever started this may be killed, and then nobody wants the answers. A container has no parent. */
    static void endWithParent() {
        ProcessHandle.current().parent().ifPresent(
                parent -> parent.onExit().thenRun(() -> fail("the parent process is gone")));
    }

    static Object valueOf(Object object, String field) throws Exception {
        return valueOf(object, object.getClass().getDeclaredField(field));
    }

    static Object valueOf(Object object, Field field) throws Exception {
        field.setAccessible(true);
        return field.get(object);
    }

    public static void main(String[] args) throws Exception {
        endWithParent();
        List<String> commands = Files.readAllLines(Path.of(args[0]));
        net.minecraft.server.Main.main(new String[] {"nogui"});
        MinecraftServer found = null;
        while (found == null || !found.isReady()) {
            Thread.sleep(100);
            found = findServer();
        }
        MinecraftServer server = found;
        try (PrintWriter out = new PrintWriter(args[1], "UTF-8")) {
            server.submit(() -> run(server.overworld(), commands, out)).join();
        } catch (Throwable e) {
            e.printStackTrace();
            fail("the referee failed");
        }
        server.halt(false);
    }

    static void run(ServerLevel level, List<String> commands, PrintWriter out) {
        Map<BlockPos, Integer> blocks = new LinkedHashMap<>();
        Walker player = null;
        for (String command : commands) {
            String[] f = command.split(" ");
            switch (f[0]) {
                case "A" -> {
                    blocks.keySet().forEach(pos -> level.setBlock(pos, Block.stateById(0), NO_UPDATES));
                    blocks.clear();
                    level.getRandom().setSeed(Long.parseLong(f[1]));
                    player = new Walker(level);
                    player.getRandom().setSeed(Long.parseLong(f[1]));
                    out.println("A");
                }
                case "B" -> {
                    BlockPos pos = new BlockPos(Integer.parseInt(f[1]), Integer.parseInt(f[2]), Integer.parseInt(f[3]));
                    int state = Integer.parseInt(f[4]);
                    level.setBlock(pos, Block.stateById(state), NO_UPDATES);
                    blocks.put(pos, state);
                }
                case "P" -> player.getAttribute(BuiltInRegistries.ATTRIBUTE.get(Identifier.withDefaultNamespace(f[1]))
                        .orElseThrow()).setBaseValue(Double.parseDouble(f[2]));
                case "S" -> {
                    // the fluids are looked for only where the chunks around are there
                    int x = (int) Math.floor(Double.parseDouble(f[1])) >> 4;
                    int z = (int) Math.floor(Double.parseDouble(f[3])) >> 4;
                    for (int i = -2; i <= 2; i++) {
                        for (int j = -2; j <= 2; j++) {
                            level.getChunk(x + i, z + j);
                        }
                    }
                    player.setPos(Double.parseDouble(f[1]), Double.parseDouble(f[2]), Double.parseDouble(f[3]));
                    player.setYRot(0);
                    player.setXRot(0);
                    writeChanges(level, blocks, out);  // some blocks do not stay even so
                }
                case "V" -> player.setDeltaMovement(
                        Double.parseDouble(f[1]), Double.parseDouble(f[2]), Double.parseDouble(f[3]));
                case "K" -> {
                    tick(player, f);
                    var v = player.getDeltaMovement();
                    out.println("T " + player.getX() + " " + player.getY() + " " + player.getZ() + " "
                            + v.x + " " + v.y + " " + v.z + " " + (player.onGround() ? 1 : 0));
                    writeChanges(level, blocks, out);
                }
                default -> throw new IllegalArgumentException(command);
            }
        }
    }

    static void tick(Walker player, String[] f) {
        boolean sneaks = f[4].equals("1");
        double factor = sneaks ? player.getAttributeValue(Attributes.SNEAKING_SPEED) : 1;
        player.setShiftKeyDown(sneaks);
        player.setJumping(f[3].equals("1"));
        player.setSprinting(f[5].equals("1"));
        player.xxa = (float) (Double.parseDouble(f[1]) * factor);
        player.zza = (float) (Double.parseDouble(f[2]) * factor);
        player.setOldPosAndRot();
        player.tick();
    }

    /** Such as farmland that was trampled. A client gets to know it from the server too. */
    static void writeChanges(ServerLevel level, Map<BlockPos, Integer> blocks, PrintWriter out) {
        for (Map.Entry<BlockPos, Integer> block : blocks.entrySet()) {
            int state = Block.getId(level.getBlockState(block.getKey()));
            if (state != block.getValue()) {
                block.setValue(state);
                BlockPos pos = block.getKey();
                out.println("W " + pos.getX() + " " + pos.getY() + " " + pos.getZ() + " " + state);
            }
        }
    }
}
