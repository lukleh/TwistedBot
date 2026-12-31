import java.io.PrintWriter;
import java.lang.reflect.Field;
import java.util.ArrayList;
import java.util.Collection;
import java.util.List;
import java.util.Map;
import java.util.function.Predicate;

import net.minecraft.SharedConstants;
import net.minecraft.core.Holder;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.server.Bootstrap;
import net.minecraft.world.effect.MobEffect;
import net.minecraft.world.effect.MobEffectInstance;
import net.minecraft.world.entity.EntityType;
import net.minecraft.world.entity.LivingEntity;
import net.minecraft.world.entity.SpawnPlacements;
import net.minecraft.world.entity.ai.attributes.DefaultAttributes;
import net.minecraft.world.entity.ai.village.poi.PoiType;
import net.minecraft.world.entity.ai.village.poi.PoiTypes;
import net.minecraft.world.item.Item;
import net.minecraft.world.level.block.Block;
import net.minecraft.world.level.block.CandleCakeBlock;
import net.minecraft.world.level.block.ConcretePowderBlock;
import net.minecraft.world.level.block.FlowerPotBlock;
import net.minecraft.world.level.block.SuspiciousEffectHolder;
import net.minecraft.world.level.block.WeatheringCopper;
import net.minecraft.world.level.block.entity.BeaconBlockEntity;
import net.minecraft.world.level.block.state.BlockState;

/**
 * Prints what the game holds as tables in its code and not in its data, one line for each fact: "kind name value...".
 * Run through update.py, never by hand. What the kinds are for is said in knowledge/game.py.
 */
public class Know {
    static String name(Block block) {
        return BuiltInRegistries.BLOCK.getKey(block).getPath();
    }

    static String name(Item item) {
        return BuiltInRegistries.ITEM.getKey(item).getPath();
    }

    static Object read(Class<?> c, String field, Object of) throws Exception {
        Field f = c.getDeclaredField(field);
        f.setAccessible(true);
        return f.get(of);
    }

    static void items(PrintWriter w) {
        for (Item item : BuiltInRegistries.ITEM) {
            if (item.getCraftingRemainder() != null) {
                w.println("remainder " + name(item) + " " + item.getCraftingRemainder().item().unwrapKey().get().identifier().getPath());
            }
        }
    }

    static void blocks(PrintWriter w) throws Exception {
        for (Block block : BuiltInRegistries.BLOCK) {
            block.getLootTable().ifPresent(key -> w.println("table " + name(block) + " " + key.identifier().getPath()));
            w.println("item " + name(block) + " " + name(block.asItem()));
            int light = 0;
            for (BlockState s : block.getStateDefinition().getPossibleStates()) {
                light = Math.max(light, s.getLightEmission());
            }
            if (light > 0) {
                w.println("light " + name(block) + " " + light);
            }
            if (block instanceof FlowerPotBlock pot) {
                w.println("pot " + name(block) + " " + name(pot.getPotted()));
            }
            if (block instanceof CandleCakeBlock) {
                w.println("candle_cake " + name(block) + " " + name((Block) read(CandleCakeBlock.class, "candleBlock", block)));
            }
            if (block instanceof ConcretePowderBlock) {
                w.println("concrete " + name(block) + " " + name((Block) read(ConcretePowderBlock.class, "concrete", block)));
            }
            if (block instanceof SuspiciousEffectHolder holder) {
                holder.getSuspiciousEffects().effects().forEach(e ->
                        w.println("stew " + name(block) + " " + name(e.effect()) + " " + e.duration()));
            }
        }
        WeatheringCopper.NEXT_BY_BLOCK.get().forEach((from, to) -> w.println("weathers " + name(from) + " " + name(to)));
    }

    static String name(Holder<MobEffect> effect) {
        return BuiltInRegistries.MOB_EFFECT.getKey(effect.value()).getPath();
    }

    static void effects(PrintWriter w) {
        for (MobEffect effect : BuiltInRegistries.MOB_EFFECT) {
            w.println("effect " + BuiltInRegistries.MOB_EFFECT.getKey(effect).getPath() + " "
                    + effect.getCategory().name().toLowerCase());
        }
        for (var potion : BuiltInRegistries.POTION) {
            for (MobEffectInstance e : potion.getEffects()) {
                w.println("potion " + BuiltInRegistries.POTION.getKey(potion).getPath() + " " + name(e.getEffect()) + " "
                        + e.getAmplifier() + " " + e.getDuration());
            }
        }
        int level = 0;
        for (List<Holder<MobEffect>> effects : BeaconBlockEntity.BEACON_EFFECTS) {
            level++;
            for (Holder<MobEffect> effect : effects) {
                w.println("beacon " + level + " " + name(effect));
            }
        }
    }

    @SuppressWarnings("unchecked")
    static void mobs(PrintWriter w) throws Exception {
        var spawns = (Map<EntityType<?>, ?>) read(SpawnPlacements.class, "DATA_BY_TYPE", null);
        for (EntityType<?> type : BuiltInRegistries.ENTITY_TYPE) {
            String name = BuiltInRegistries.ENTITY_TYPE.getKey(type).getPath();
            w.println("entity " + name + " " + type.getCategory().getName());
            if (!DefaultAttributes.hasSupplier(type)) {
                continue;
            }
            var attributes = DefaultAttributes.getSupplier((EntityType<? extends LivingEntity>) type);
            BuiltInRegistries.ATTRIBUTE.listElements().forEach(a -> {
                if (attributes.hasAttribute(a)) {
                    w.println("attribute " + name + " " + a.key().identifier().getPath() + " " + attributes.getBaseValue(a));
                }
            });
            if (spawns.containsKey(type)) {
                var where = SpawnPlacements.getPlacementType(type);
                for (Field f : net.minecraft.world.entity.SpawnPlacementTypes.class.getFields()) {
                    if (f.get(null) == where) {
                        w.println("spawns " + name + " " + f.getName().toLowerCase());
                    }
                }
            }
        }
    }

    @SuppressWarnings("unchecked")
    static void jobs(PrintWriter w) throws Exception {
        var types = (Map<BlockState, Holder<PoiType>>) read(PoiTypes.class, "TYPE_BY_STATE", null);
        for (var job : BuiltInRegistries.VILLAGER_PROFESSION) {
            String name = BuiltInRegistries.VILLAGER_PROFESSION.getKey(job).getPath();
            Predicate<Holder<PoiType>> held = job.heldJobSite();
            Collection<String> blocks = new java.util.TreeSet<>();
            types.forEach((state, type) -> {
                if (held.test(type)) {
                    blocks.add(name(state.getBlock()));
                }
            });
            for (String block : blocks) {
                w.println("job " + name + " " + block);
            }
        }
    }

    public static void main(String[] args) throws Exception {
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        try (PrintWriter w = new PrintWriter(args[0], "UTF-8")) {
            items(w);
            blocks(w);
            effects(w);
            mobs(w);
            jobs(w);
        }
        System.exit(0);
    }
}
