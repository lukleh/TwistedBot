import java.io.PrintWriter;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;

import io.netty.buffer.ByteBufUtil;
import io.netty.buffer.Unpooled;
import net.minecraft.SharedConstants;
import net.minecraft.core.BlockPos;
import net.minecraft.core.RegistryAccess;
import net.minecraft.core.component.TypedDataComponent;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.network.RegistryFriendlyByteBuf;
import net.minecraft.resources.RegistryDataLoader;
import net.minecraft.server.Bootstrap;
import net.minecraft.server.RegistryLayer;
import net.minecraft.server.packs.PackResources;
import net.minecraft.server.packs.PackType;
import net.minecraft.server.packs.repository.ServerPacksSource;
import net.minecraft.server.packs.resources.MultiPackResourceManager;
import net.minecraft.tags.TagLoader;
import net.minecraft.world.item.Item;
import net.minecraft.world.level.EmptyBlockGetter;
import net.minecraft.world.level.block.Block;
import net.minecraft.world.level.block.state.BlockState;
import net.minecraft.world.level.material.FluidState;
import net.minecraft.world.phys.AABB;
import net.minecraft.world.phys.shapes.VoxelShape;

/**
 * Prints the block facts that Mojang's own "--reports" generator leaves out: collision and outline
 * boxes, fluids, friction. Run through update.py, never by hand.
 *
 * Line format: "B name friction speedFactor jumpFactor", followed by one
 * "S id collisionBoxes | outlineBoxes | fluid amount height" line for each state of that block.
 *
 * The second file has examples of the data components that items have from the start, for the tests: "name hex",
 * the shortest and the longest value of each kind as the server sends it, with the number of the kind.
 */
public class Extract {
    static String boxes(VoxelShape shape) {
        List<String> out = new ArrayList<>();
        for (AABB b : shape.toAabbs()) {
            out.add(b.minX + "," + b.minY + "," + b.minZ + "," + b.maxX + "," + b.maxY + "," + b.maxZ);
        }
        return out.isEmpty() ? "-" : String.join(";", out);
    }

    /** The registries with what the data pack of the game adds, as a server has them. */
    static RegistryAccess registries() throws Exception {
        var resources = new MultiPackResourceManager(PackType.SERVER_DATA,
                List.<PackResources>of(ServerPacksSource.createVanillaPackSource().fullResources()));
        var layers = RegistryLayer.createRegistryAccess();
        var builtIn = layers.getLayer(RegistryLayer.STATIC);
        var tags = TagLoader.loadTagsForExistingRegistries(resources, builtIn);
        var world = RegistryDataLoader.load(resources, TagLoader.buildUpdatedLookups(builtIn, tags),
                RegistryDataLoader.WORLD_REGISTRIES, Runnable::run).get();
        tags.forEach(t -> t.apply());
        return layers.replaceFrom(RegistryLayer.WORLD, world).compositeAccess();
    }

    static void components(PrintWriter w) throws Exception {
        RegistryAccess registries = registries();
        BuiltInRegistries.DATA_COMPONENT_INITIALIZERS.build(registries).forEach(p -> p.apply());
        Map<String, String> shortest = new TreeMap<>(), longest = new TreeMap<>();
        for (Item item : BuiltInRegistries.ITEM) {
            for (TypedDataComponent<?> component : item.components()) {
                var buffer = new RegistryFriendlyByteBuf(Unpooled.buffer(), registries);
                TypedDataComponent.STREAM_CODEC.encode(buffer, component);
                String hex = ByteBufUtil.hexDump(buffer);
                String name = BuiltInRegistries.DATA_COMPONENT_TYPE.getKey(component.type()).getPath();
                shortest.merge(name, hex, (a, b) -> b.length() < a.length() ? b : a);
                longest.merge(name, hex, (a, b) -> b.length() > a.length() ? b : a);
            }
        }
        shortest.forEach((name, hex) -> w.println(name + " " + hex));
        longest.forEach((name, hex) -> w.println(name + " " + hex));
    }

    public static void main(String[] args) throws Exception {
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        try (PrintWriter w = new PrintWriter(args[0], "UTF-8")) {
            for (Block block : BuiltInRegistries.BLOCK) {
                w.println("B " + BuiltInRegistries.BLOCK.getKey(block).getPath() + " " + block.getFriction() + " "
                        + block.getSpeedFactor() + " " + block.getJumpFactor());
                for (BlockState s : block.getStateDefinition().getPossibleStates()) {
                    FluidState f = s.getFluidState();
                    w.println("S " + Block.getId(s) + " " + boxes(s.getCollisionShape(EmptyBlockGetter.INSTANCE, BlockPos.ZERO))
                            + " " + boxes(s.getShape(EmptyBlockGetter.INSTANCE, BlockPos.ZERO)) + " "
                            + BuiltInRegistries.FLUID.getKey(f.getType()).getPath() + " " + f.getAmount() + " "
                            + (f.isEmpty() ? 0.0f : f.getOwnHeight()));
                }
            }
        }
        try (PrintWriter w = new PrintWriter(args[1], "UTF-8")) {
            components(w);
        }
        System.exit(0);
    }
}
