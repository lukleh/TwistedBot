import java.io.PrintWriter;
import java.lang.classfile.ClassFile;
import java.lang.classfile.ClassModel;
import java.lang.classfile.ClassTransform;
import java.lang.classfile.CodeModel;
import java.lang.classfile.Instruction;
import java.lang.classfile.MethodModel;
import java.lang.classfile.Opcode;
import java.lang.classfile.attribute.CodeAttribute;
import java.lang.classfile.instruction.BranchInstruction;
import java.lang.classfile.instruction.FieldInstruction;
import java.lang.classfile.instruction.InvokeDynamicInstruction;
import java.lang.classfile.instruction.InvokeInstruction;
import java.lang.classfile.instruction.ReturnInstruction;
import java.lang.constant.DirectMethodHandleDesc;
import java.lang.reflect.Field;
import java.util.ArrayList;
import java.util.Collection;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;
import java.util.TreeSet;
import java.util.function.Predicate;
import java.util.jar.JarFile;

import net.minecraft.SharedConstants;
import net.minecraft.core.Holder;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.resources.ResourceKey;
import net.minecraft.server.Bootstrap;
import net.minecraft.util.valueproviders.IntProvider;
import net.minecraft.world.effect.MobEffect;
import net.minecraft.world.effect.MobEffectInstance;
import net.minecraft.world.entity.EntityType;
import net.minecraft.world.entity.EntityTypes;
import net.minecraft.world.entity.LivingEntity;
import net.minecraft.world.entity.SpawnPlacements;
import net.minecraft.world.entity.ai.attributes.DefaultAttributes;
import net.minecraft.world.entity.ai.village.poi.PoiType;
import net.minecraft.world.entity.ai.village.poi.PoiTypes;
import net.minecraft.world.entity.npc.villager.VillagerData;
import net.minecraft.world.item.Item;
import net.minecraft.world.item.Items;
import net.minecraft.world.level.block.Block;
import net.minecraft.world.level.block.Blocks;
import net.minecraft.world.level.block.CandleCakeBlock;
import net.minecraft.world.level.block.ConcretePowderBlock;
import net.minecraft.world.level.block.DropExperienceBlock;
import net.minecraft.world.level.block.FlowerPotBlock;
import net.minecraft.world.level.block.SuspiciousEffectHolder;
import net.minecraft.world.level.block.WeatheringCopper;
import net.minecraft.world.level.block.entity.BeaconBlockEntity;
import net.minecraft.world.level.block.state.BlockState;
import net.minecraft.world.level.storage.loot.BuiltInLootTables;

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
            if (block instanceof DropExperienceBlock) {
                IntProvider points = (IntProvider) read(DropExperienceBlock.class, "xpRange", block);
                w.println("experience " + name(block) + " " + (points.minInclusive() + points.maxInclusive()) / 2.0);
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
        allowed(w);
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

    /** Which method says whether a mob may come by itself at a place, as the class registers it. */
    static void allowed(PrintWriter w) throws Exception {
        ClassModel c = ClassFile.of().parse(SpawnPlacements.class.getResourceAsStream("SpawnPlacements.class").readAllBytes());
        for (MethodModel m : c.methods()) {
            if (!m.methodName().equalsString("<clinit>")) {
                continue;
            }
            String mob = null;
            for (var element : m.code().get()) {
                if (element instanceof FieldInstruction f && f.opcode() == Opcode.GETSTATIC) {
                    String thing = constant(f.owner().asInternalName(), f.name().stringValue());
                    mob = thing == null ? mob : thing.substring(4);
                } else if (element instanceof InvokeDynamicInstruction i) {
                    for (Object argument : i.bootstrapArgs()) {
                        if (argument instanceof DirectMethodHandleDesc method) {
                            String owner = method.owner().displayName();
                            w.println("allowed " + mob + " " + owner.substring(owner.lastIndexOf('.') + 1) + "." + method.methodName());
                        }
                    }
                }
            }
        }
    }

    /** What methods of mobs put into their hands or on their bodies: they may drop it. */
    static void wears(PrintWriter w, String path, ClassModel c) throws Exception {
        for (MethodModel m : c.methods()) {
            var things = new TreeSet<String>();
            boolean puts = m.methodName().stringValue().startsWith("populate");
            for (var element : m.code().map(CodeModel::elementList).orElse(List.of())) {
                if (element instanceof FieldInstruction f && f.opcode() == Opcode.GETSTATIC) {
                    String thing = constant(f.owner().asInternalName(), f.name().stringValue());
                    if (thing != null && thing.startsWith("item:")) {
                        things.add(thing);
                    }
                }
                puts |= element instanceof InvokeInstruction i && i.name().equalsString("setItemSlot");
            }
            if (puts) {
                things.forEach(t -> w.println("wears " + path.substring(path.lastIndexOf('/') + 1, path.length() - 6) + "."
                        + m.methodName() + " " + t));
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
        int level = 0;
        for (int points : (int[]) read(VillagerData.class, "NEXT_LEVEL_XP_THRESHOLDS", null)) {
            level++;
            w.println("level " + level + " " + points);
        }
    }

    static final Map<String, Class<?>> CONSTANTS = Map.of("Blocks", Blocks.class, "Items", Items.class,
            "EntityTypes", EntityTypes.class, "BuiltInLootTables", BuiltInLootTables.class);

    /** The thing in a constant, such as "block:stone" for Blocks.STONE, or nothing for a constant of another kind. */
    static String constant(String owner, String field) throws Exception {
        Class<?> c = CONSTANTS.get(owner.substring(owner.lastIndexOf('/') + 1));
        if (c == null || !c.getName().replace('.', '/').equals(owner)) {
            return null;
        }
        Object value = read(c, field, null);
        return value instanceof Block b ? "block:" + name(b)
                : value instanceof Item i ? "item:" + name(i)
                : value instanceof EntityType<?> e ? "mob:" + BuiltInRegistries.ENTITY_TYPE.getKey(e).getPath()
                : value instanceof ResourceKey<?> k ? "loot:" + k.identifier().getPath() : null;
    }

    /** What the classes that build structures and features mention: all that they place, and some that they look at. */
    static void mentions(PrintWriter w) throws Exception {
        var jar = Block.class.getProtectionDomain().getCodeSource().getLocation();
        Map<String, Collection<String>> found = new TreeMap<>();
        try (JarFile file = new JarFile(new java.io.File(jar.toURI()))) {
            for (var entry : java.util.Collections.list(file.entries())) {
                String path = entry.getName();
                if (!path.startsWith("net/minecraft/world/level/levelgen/") || !path.endsWith(".class")) {
                    continue;
                }
                ClassModel c = ClassFile.of().parse(file.getInputStream(entry).readAllBytes());
                for (MethodModel m : c.methods()) {
                    if (m.code().isEmpty()) {
                        continue;
                    }
                    for (var element : m.code().get()) {
                        if (element instanceof FieldInstruction f && f.opcode() == Opcode.GETSTATIC) {
                            String thing = constant(f.owner().asInternalName(), f.name().stringValue());
                            if (thing != null) {
                                String of = path.substring(path.lastIndexOf('/') + 1, path.length() - 6);
                                found.computeIfAbsent(of, k -> new TreeSet<>()).add(thing);
                            }
                        }
                    }
                }
            }
        }
        found.forEach((c, things) -> things.forEach(t -> w.println("mentions " + c + " " + t)));
    }

    /**
     * A sum over each method, so that somebody looks again at those that knowledge/rules.json is about when they change.
     * It is over what the instructions say, and not over the bytes: the numbers in them point into a table of the whole
     * class, and all move when another method of it changes.
     */
    static void methods(PrintWriter w) throws Exception {
        checkSums();
        var jar = Block.class.getProtectionDomain().getCodeSource().getLocation();
        try (JarFile file = new JarFile(new java.io.File(jar.toURI()))) {
            for (var entry : java.util.Collections.list(file.entries())) {
                String path = entry.getName();
                if (path.matches("net/minecraft/(world|server/(level|network)|core/cauldron)/.*\\.class")) {
                    ClassModel c = ClassFile.of().parse(file.getInputStream(entry).readAllBytes());
                    sums(c).forEach((name, sum) -> w.println("method "
                            + path.substring(path.lastIndexOf('/') + 1, path.length() - 6) + "." + name + " " + sum));
                    if (path.startsWith("net/minecraft/world/entity/")) {
                        wears(w, path, c);
                    }
                }
            }
        }
    }

    /** Another table with the names in another order changes no sum, and one instruction changes the sum of its method. */
    static void checkSums() throws Exception {
        ClassModel c = ClassFile.of().parse(Block.class.getResourceAsStream("Block.class").readAllBytes());
        ClassFile fresh = ClassFile.of(ClassFile.ConstantPoolSharingOption.NEW_POOL);
        byte[] moved = fresh.build(c.thisClass().asSymbol(), b -> {
            b.constantPool().utf8Entry("a name that moves all others");
            c.forEach(b::with);
        });
        byte[] changed = fresh.transformClass(c, ClassTransform.transformingMethodBodies(
                m -> m.methodName().equalsString("popExperience"), (b, e) -> {
                    if (e instanceof ReturnInstruction) {
                        b.nop();
                    }
                    b.with(e);
                }));
        var before = sums(c);
        var after = sums(ClassFile.of().parse(changed));
        if (!before.equals(sums(ClassFile.of().parse(moved))) || before.get("popExperience").equals(after.remove("popExperience"))
                || !before.entrySet().containsAll(after.entrySet())) {
            throw new IllegalStateException("the sums of methods do not work");
        }
    }

    /** By the name of the method. Those that have the same name count together, and lambdas to the method they are in. */
    static Map<String, String> sums(ClassModel c) {
        Map<String, List<String>> texts = new TreeMap<>();
        for (MethodModel m : c.methods()) {
            String name = m.methodName().stringValue();
            String of = name.startsWith("lambda$") ? name.split("\\$")[1] : name;
            StringBuilder text = new StringBuilder(m.methodType().stringValue());
            m.code().ifPresent(code -> code.forEach(e -> {
                switch (e) {
                    case BranchInstruction b -> text.append('\n').append(b.opcode()).append(' ').append(
                            ((CodeAttribute) code).labelToBci(b.target()));
                    case InvokeDynamicInstruction i -> text.append('\n').append(i.name()).append(i.type()).append(
                            i.bootstrapArgs().stream().map(Know::plain).toList());
                    case Instruction i -> text.append('\n').append(i);
                    default -> { } // numbers of lines, names of variables
                }
            }));
            texts.computeIfAbsent(of, k -> new ArrayList<>()).add(text.toString());
        }
        Map<String, String> out = new TreeMap<>();
        texts.forEach((name, all) -> out.put(name, sum(String.join("\n", all.stream().sorted().toList()))));
        return out;
    }

    /** The name of a lambda has a number, which moves when there is one more before it. */
    static String plain(Object argument) {
        return argument.toString().replaceAll("(lambda\\$\\w+)\\$\\d+", "$1");
    }

    static String sum(String text) {
        try {
            byte[] all = java.security.MessageDigest.getInstance("SHA-256").digest(text.getBytes("UTF-8"));
            return java.util.HexFormat.of().formatHex(all, 0, 6);
        } catch (Exception e) {
            throw new IllegalStateException(e);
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
            mentions(w);
            methods(w);
        }
        System.exit(0);
    }
}
