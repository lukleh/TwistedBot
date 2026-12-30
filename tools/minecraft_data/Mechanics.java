import java.io.PrintWriter;
import java.lang.reflect.Method;
import java.util.List;

import net.minecraft.SharedConstants;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.server.Bootstrap;
import net.minecraft.world.entity.Entity;
import net.minecraft.world.entity.EntityType;
import net.minecraft.world.entity.EntityTypes;
import net.minecraft.world.entity.LivingEntity;
import net.minecraft.world.entity.Mob;
import net.minecraft.world.item.BlockItem;
import net.minecraft.world.item.Item;
import net.minecraft.world.level.block.Block;
import net.minecraft.world.level.block.state.BlockBehaviour;

/**
 * Prints which class decides what happens when something is done with a block, an item or an entity: "kind what class
 * name". Those with the same class work alike. Run through checklist.py, never by hand.
 */
public class Mechanics {
    static final List<Class<?>> ROOTS = List.of(Block.class, BlockBehaviour.class, Item.class, Entity.class,
            LivingEntity.class, Mob.class);

    static void print(PrintWriter w, String kind, String name, Class<?> c, String... methods) {
        for (String method : methods) {
            for (Class<?> k = c; k != null && !ROOTS.contains(k); k = k.getSuperclass()) {
                if (declares(k, method)) {
                    w.println(kind + " " + method + " " + k.getSimpleName() + " " + name);
                    break;
                }
            }
        }
    }

    static boolean declares(Class<?> c, String method) {
        for (Method m : c.getDeclaredMethods()) {
            if (m.getName().equals(method) && !m.isBridge()) {
                return true;
            }
        }
        return false;
    }

    /** The classes of the entities are only in the types of the constants. */
    static Class<?> classOf(EntityType<?> type) throws Exception {
        for (var field : EntityTypes.class.getFields()) {
            if (field.get(null) == type && field.getGenericType() instanceof java.lang.reflect.ParameterizedType p
                    && p.getActualTypeArguments()[0] instanceof Class<?> c) {
                return c;
            }
        }
        throw new IllegalStateException("no class for " + type);
    }

    public static void main(String[] args) throws Exception {
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        try (PrintWriter w = new PrintWriter(args[0], "UTF-8")) {
            for (Block block : BuiltInRegistries.BLOCK) {
                print(w, "block", BuiltInRegistries.BLOCK.getKey(block).getPath(), block.getClass(), "useItemOn",
                        "useWithoutItem", "attack", "entityInside", "stepOn", "fallOn", "onProjectileHit", "isSignalSource");
            }
            for (Item item : BuiltInRegistries.ITEM) {
                String name = BuiltInRegistries.ITEM.getKey(item).getPath();
                print(w, "item", name, item.getClass(), "use", "useOn", "interactLivingEntity", "releaseUsing");
                if (item instanceof BlockItem blockItem) {
                    Class<?> k = blockItem.getBlock().getClass();
                    while (k != Block.class && !declares(k, "getStateForPlacement")) {
                        k = k.getSuperclass();
                    }
                    w.println("item place " + k.getSimpleName() + " " + name);
                }
            }
            for (EntityType<?> type : BuiltInRegistries.ENTITY_TYPE) {
                String name = BuiltInRegistries.ENTITY_TYPE.getKey(type).getPath();
                print(w, "entity", name, classOf(type), "mobInteract", "interact");
                w.println("entity category " + type.getCategory().getName() + " " + name);
            }
        }
        System.exit(0);
    }
}
