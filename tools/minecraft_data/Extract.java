import java.io.PrintWriter;
import java.lang.reflect.Field;
import java.lang.reflect.ParameterizedType;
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
import net.minecraft.core.particles.SimpleParticleType;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.network.RegistryFriendlyByteBuf;
import net.minecraft.network.syncher.EntityDataAccessor;
import net.minecraft.network.syncher.EntityDataSerializers;
import net.minecraft.resources.RegistryDataLoader;
import net.minecraft.server.Bootstrap;
import net.minecraft.server.RegistryLayer;
import net.minecraft.server.packs.PackResources;
import net.minecraft.server.packs.PackType;
import net.minecraft.server.packs.repository.ServerPacksSource;
import net.minecraft.server.packs.resources.MultiPackResourceManager;
import net.minecraft.tags.TagLoader;
import net.minecraft.world.entity.EntityType;
import net.minecraft.world.entity.EntityTypes;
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
 * Line format: "B name friction speedFactor jumpFactor hardness needsTool", followed by one
 * "S id collisionBoxes | outlineBoxes | fluid amount height" line for each state of that block.
 *
 * The second file has the data components that items have from the start: "item component hex", as the server sends
 * them, with the number of the kind.
 *
 * The third file has what the server says about entities: "S name" for the kinds of values in the order of their numbers
 * and "E entity index name" for the fields of each entity, and "P name" for the particles that are sent with more than
 * their kind.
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
        for (Item item : BuiltInRegistries.ITEM) {
            String itemName = BuiltInRegistries.ITEM.getKey(item).getPath();
            for (TypedDataComponent<?> component : item.components()) {
                var buffer = new RegistryFriendlyByteBuf(Unpooled.buffer(), registries);
                TypedDataComponent.STREAM_CODEC.encode(buffer, component);
                w.println(itemName + " " + BuiltInRegistries.DATA_COMPONENT_TYPE.getKey(component.type()).getPath() + " "
                        + ByteBufUtil.hexDump(buffer));
            }
        }
    }

    static void entities(PrintWriter w) throws Exception {
        Map<Integer, String> kinds = new TreeMap<>();
        for (Field f : EntityDataSerializers.class.getFields()) {
            if (f.get(null) instanceof net.minecraft.network.syncher.EntityDataSerializer<?> s) {
                kinds.put(EntityDataSerializers.getSerializedId(s), f.getName());
            }
        }
        kinds.forEach((id, name) -> w.println("S " + id + " " + name));
        for (var particle : BuiltInRegistries.PARTICLE_TYPE) {
            if (!(particle instanceof SimpleParticleType)) {
                w.println("P " + BuiltInRegistries.PARTICLE_TYPE.getKey(particle).getPath());
            }
        }
        for (Field type : EntityTypes.class.getFields()) {
            if (!(type.get(null) instanceof EntityType<?> t)) {
                continue;
            }
            var argument = ((ParameterizedType) type.getGenericType()).getActualTypeArguments()[0];
            Map<Integer, String> fields = new TreeMap<>();
            for (Class<?> c = (Class<?>) argument; c != null; c = c.getSuperclass()) {
                for (Field f : c.getDeclaredFields()) {
                    if (f.getType() == EntityDataAccessor.class) {
                        f.setAccessible(true);
                        fields.put(((EntityDataAccessor<?>) f.get(null)).id(), f.getName());
                    }
                }
            }
            String name = BuiltInRegistries.ENTITY_TYPE.getKey(t).getPath();
            fields.forEach((id, field) -> w.println("E " + name + " " + id + " " + field));
        }
    }

    /** The same for all states of the block. */
    static float hardness(Block block) {
        float hardness = block.defaultBlockState().getDestroySpeed(EmptyBlockGetter.INSTANCE, BlockPos.ZERO);
        for (BlockState s : block.getStateDefinition().getPossibleStates()) {
            if (s.getDestroySpeed(EmptyBlockGetter.INSTANCE, BlockPos.ZERO) != hardness
                    || s.requiresCorrectToolForDrops() != block.defaultBlockState().requiresCorrectToolForDrops()) {
                throw new IllegalStateException("the hardness depends on the state: " + s);
            }
        }
        return hardness;
    }

    public static void main(String[] args) throws Exception {
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        try (PrintWriter w = new PrintWriter(args[0], "UTF-8")) {
            for (Block block : BuiltInRegistries.BLOCK) {
                w.println("B " + BuiltInRegistries.BLOCK.getKey(block).getPath() + " " + block.getFriction() + " "
                        + block.getSpeedFactor() + " " + block.getJumpFactor()
                        + " " + hardness(block) + " " + block.defaultBlockState().requiresCorrectToolForDrops());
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
        try (PrintWriter w = new PrintWriter(args[2], "UTF-8")) {
            entities(w);
        }
        System.exit(0);
    }
}
