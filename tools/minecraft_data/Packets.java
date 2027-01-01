import java.io.PrintWriter;
import java.lang.reflect.Field;
import java.util.ArrayList;
import java.util.BitSet;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.Set;

import io.netty.buffer.ByteBufUtil;
import io.netty.buffer.Unpooled;
import net.minecraft.SharedConstants;
import net.minecraft.core.BlockPos;
import net.minecraft.core.Direction;
import net.minecraft.core.GlobalPos;
import net.minecraft.core.Holder;
import net.minecraft.core.HolderSet;
import net.minecraft.core.PositionAndRotation;
import net.minecraft.core.Registry;
import net.minecraft.core.RegistryAccess;
import net.minecraft.core.RegistrySynchronization;
import net.minecraft.core.component.DataComponents;
import net.minecraft.core.particles.ExplosionParticleInfo;
import net.minecraft.core.particles.ParticleTypes;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.core.registries.Registries;
import net.minecraft.nbt.CompoundTag;
import net.minecraft.nbt.NbtOps;
import net.minecraft.nbt.Tag;
import net.minecraft.network.RegistryFriendlyByteBuf;
import net.minecraft.network.codec.StreamCodec;
import net.minecraft.network.protocol.configuration.ClientboundRegistryDataPacket;
import net.minecraft.network.protocol.game.*;
import net.minecraft.resources.Identifier;
import net.minecraft.resources.RegistryDataLoader;
import net.minecraft.resources.ResourceKey;
import net.minecraft.server.Bootstrap;
import net.minecraft.server.RegistryLayer;
import net.minecraft.server.packs.PackResources;
import net.minecraft.server.packs.PackType;
import net.minecraft.server.packs.repository.ServerPacksSource;
import net.minecraft.server.packs.resources.MultiPackResourceManager;
import net.minecraft.sounds.SoundSource;
import net.minecraft.tags.TagLoader;
import net.minecraft.util.random.WeightedList;
import net.minecraft.world.Difficulty;
import net.minecraft.world.InteractionHand;
import net.minecraft.world.attribute.BedRule;
import net.minecraft.world.attribute.EnvironmentAttribute;
import net.minecraft.world.attribute.EnvironmentAttributeMap;
import net.minecraft.world.attribute.EnvironmentAttributes;
import net.minecraft.world.effect.MobEffectInstance;
import net.minecraft.world.effect.MobEffects;
import net.minecraft.world.entity.EntityTypes;
import net.minecraft.world.entity.player.Input;
import net.minecraft.world.food.VillagerFood;
import net.minecraft.world.item.DyeColor;
import net.minecraft.world.item.Instruments;
import net.minecraft.world.item.ItemStack;
import net.minecraft.world.item.ItemStackTemplate;
import net.minecraft.world.item.Items;
import net.minecraft.world.item.alchemy.PotionContents;
import net.minecraft.world.item.alchemy.Potions;
import net.minecraft.world.item.component.Bees;
import net.minecraft.world.item.component.BlockItemStateProperties;
import net.minecraft.world.item.component.BundleContents;
import net.minecraft.world.item.component.ChargedProjectiles;
import net.minecraft.world.item.component.CustomData;
import net.minecraft.world.item.component.InstrumentComponent;
import net.minecraft.world.item.component.MobVisibility;
import net.minecraft.world.item.component.OminousBottleAmplifier;
import net.minecraft.world.item.component.SuspiciousStewEffects;
import net.minecraft.world.item.component.Tool;
import net.minecraft.world.item.component.TypedEntityData;
import net.minecraft.world.item.enchantment.Enchantment;
import net.minecraft.world.item.enchantment.Enchantments;
import net.minecraft.world.item.enchantment.ItemEnchantments;
import net.minecraft.world.item.trading.ItemCost;
import net.minecraft.world.item.trading.MerchantOffer;
import net.minecraft.world.item.trading.MerchantOffers;
import net.minecraft.world.level.ChunkPos;
import net.minecraft.world.level.GameType;
import net.minecraft.world.level.Level;
import net.minecraft.world.level.block.Blocks;
import net.minecraft.world.level.block.entity.BeehiveBlockEntity;
import net.minecraft.world.level.block.entity.BlockEntityTypes;
import net.minecraft.world.level.block.entity.SignTextSlot;
import net.minecraft.world.level.border.WorldBorder;
import net.minecraft.world.level.dimension.BuiltinDimensionTypes;
import net.minecraft.world.level.storage.LevelData;
import net.minecraft.world.phys.BlockHitResult;
import net.minecraft.world.phys.Vec3;

/**
 * Writes packets with the codecs of the official server, for the tests of the bot: "case packet hex" on each line. The
 * tests in internal/protocol know what the values are. No value is the same as the one next to it, so that two in the
 * wrong order do not pass.
 *
 * The second file has names that the server sends as numbers: "sound number name", "sound_source number name",
 * "block_entity number name" and "potion number name [[effect,strength,ticks],...]", and
 * "dimension name {...}" with what holds in the kind of dimension and what the server does not send. Run through
 * packets.py.
 */
public class Packets {
    static PrintWriter out;
    static RegistryAccess registries;

    @SuppressWarnings({"unchecked", "rawtypes"})
    static void write(String label, String packet, StreamCodec codec, Object value) {
        var buffer = new RegistryFriendlyByteBuf(Unpooled.buffer(), registries);
        codec.encode(buffer, value);
        out.println(label + " " + packet + " " + ByteBufUtil.hexDump(buffer));
    }

    /** One whose constructor needs a whole world. The values are those of its fields, in their order. */
    static <T> T make(Class<T> type, Object... values) throws Exception {
        Field f = sun.misc.Unsafe.class.getDeclaredField("theUnsafe");
        f.setAccessible(true);
        T made = type.cast(((sun.misc.Unsafe) f.get(null)).allocateInstance(type));
        int next = 0;
        for (Field field : type.getDeclaredFields()) {
            if (!java.lang.reflect.Modifier.isStatic(field.getModifiers())) {
                field.setAccessible(true);
                field.set(made, values[next++]);
            }
        }
        if (next != values.length) {
            throw new IllegalStateException(type + " has " + next + " fields");
        }
        return made;
    }

    /** As in Extract.java. */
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

    static Holder<Enchantment> enchantment(ResourceKey<Enchantment> key) {
        return registries.lookupOrThrow(Registries.ENCHANTMENT).getOrThrow(key);
    }

    static void serverbound() throws Exception {
        var cell = new BlockPos(100, -60, -200);
        var main = InteractionHand.MAIN_HAND;
        var other = InteractionHand.OFF_HAND;
        var interact = ServerboundInteractPacket.STREAM_CODEC;
        write("interact", "interact", interact, new ServerboundInteractPacket(300, main, new Vec3(0.25, 1.5, -0.125), false));
        write("interact_other_hand_sneaking", "interact", interact,
                new ServerboundInteractPacket(300, other, new Vec3(0.25, 0.5, -0.125), true));
        write("interact_corner", "interact", interact, new ServerboundInteractPacket(7, main, Vec3.ZERO, false));
        write("interact_big", "interact", interact, new ServerboundInteractPacket(7, main, new Vec3(-5.25, 7.75, 3), false));

        for (var action : ServerboundPlayerActionPacket.Action.values()) {
            write("action_" + action.name().toLowerCase(), "player_action", ServerboundPlayerActionPacket.STREAM_CODEC,
                    new ServerboundPlayerActionPacket(action, BlockPos.ZERO, Direction.DOWN));
        }
        write("use_other_hand", "use_item", ServerboundUseItemPacket.STREAM_CODEC, new ServerboundUseItemPacket(other, 7, 90, 30));
        write("use_on_other_hand", "use_item_on", ServerboundUseItemOnPacket.STREAM_CODEC, new ServerboundUseItemOnPacket(other,
                new BlockHitResult(new Vec3(100.5, -59, -199.75), Direction.UP, cell, true, false), 7));
        write("use_on_border", "use_item_on", ServerboundUseItemOnPacket.STREAM_CODEC, new ServerboundUseItemOnPacket(main,
                new BlockHitResult(new Vec3(100.5, -59, -199.75), Direction.UP, cell, false, true), 7));

        write("button", "container_button_click", ServerboundContainerButtonClickPacket.STREAM_CODEC,
                new ServerboundContainerButtonClickPacket(3, 300));
        write("rename", "rename_item", ServerboundRenameItemPacket.STREAM_CODEC, new ServerboundRenameItemPacket("K\u016f\u0148"));
        write("trade", "select_trade", ServerboundSelectTradePacket.STREAM_CODEC, new ServerboundSelectTradePacket(5));
        write("beacon", "set_beacon", ServerboundSetBeaconPacket.STREAM_CODEC,
                new ServerboundSetBeaconPacket(Optional.of(MobEffects.HASTE), Optional.of(MobEffects.REGENERATION)));
        write("beacon_one", "set_beacon", ServerboundSetBeaconPacket.STREAM_CODEC,
                new ServerboundSetBeaconPacket(Optional.of(MobEffects.SPEED), Optional.empty()));
        write("crafter", "container_slot_state_changed", ServerboundContainerSlotStateChangedPacket.STREAM_CODEC,
                new ServerboundContainerSlotStateChangedPacket(4, 3, true));
        write("bundle", "bundle_item_selected", ServerboundSelectBundleItemPacket.STREAM_CODEC,
                new ServerboundSelectBundleItemPacket(36, 2));
        write("bundle_none", "bundle_item_selected", ServerboundSelectBundleItemPacket.STREAM_CODEC,
                new ServerboundSelectBundleItemPacket(36, -1));

        var lines = List.of("one", "", "t\u0159i", "4");
        write("sign_front", "sign_update", ServerboundSignUpdatePacket.STREAM_CODEC,
                new ServerboundSignUpdatePacket(cell, lines, SignTextSlot.FRONT));
        write("sign_back", "sign_update", ServerboundSignUpdatePacket.STREAM_CODEC,
                new ServerboundSignUpdatePacket(cell, lines, SignTextSlot.BACK));
        write("book", "edit_book", ServerboundEditBookPacket.STREAM_CODEC,
                new ServerboundEditBookPacket(5, List.of("first", "second"), Optional.empty()));
        write("book_signed", "edit_book", ServerboundEditBookPacket.STREAM_CODEC,
                new ServerboundEditBookPacket(40, List.of("first"), Optional.of("Title")));

        write("vehicle", "move_vehicle", ServerboundMoveVehiclePacket.STREAM_CODEC,
                new ServerboundMoveVehiclePacket(PositionAndRotation.of(new Vec3(1.5, 64, -2.5), 90, 30), true));
        write("paddle_left", "paddle_boat", ServerboundPaddleBoatPacket.STREAM_CODEC, new ServerboundPaddleBoatPacket(true, false));
        write("paddle_right", "paddle_boat", ServerboundPaddleBoatPacket.STREAM_CODEC, new ServerboundPaddleBoatPacket(false, true));
        for (var action : ServerboundPlayerCommandPacket.Action.values()) {
            write("command_" + action.name().toLowerCase(), "player_command", ServerboundPlayerCommandPacket.STREAM_CODEC,
                    make(ServerboundPlayerCommandPacket.class, 300, action, action.name().equals("START_RIDING_JUMP") ? 80 : 0));
        }
        String[] keys = {"forward", "backward", "left", "right", "jump", "sneak", "sprint"};
        for (int i = 0; i < keys.length; i++) {
            write("key_" + keys[i], "player_input", ServerboundPlayerInputPacket.STREAM_CODEC, new ServerboundPlayerInputPacket(
                    new Input(i == 0, i == 1, i == 2, i == 3, i == 4, i == 5, i == 6)));
        }
    }

    /** The same in the same order each time. */
    static Tag ordered(Tag tag) {
        if (!(tag instanceof CompoundTag compound)) {
            return tag;
        }
        var out = new CompoundTag();
        for (var key : new java.util.TreeSet<>(compound.keySet())) {
            out.put(key, ordered(compound.get(key)));
        }
        return out;
    }

    static CommonPlayerSpawnInfo spawn(ResourceKey<net.minecraft.world.level.dimension.DimensionType> type,
            ResourceKey<Level> level, int sea) {
        return new CommonPlayerSpawnInfo(registries.lookupOrThrow(Registries.DIMENSION_TYPE).getOrThrow(type), level,
                GameType.SURVIVAL, Optional.empty(), false, Optional.of(GlobalPos.of(Level.END, new BlockPos(1, 2, 3))), 20, sea);
    }

    static void clientbound() throws Exception {
        var cell = new BlockPos(100, -60, -200);
        write("difficulty", "change_difficulty", ClientboundChangeDifficultyPacket.STREAM_CODEC,
                new ClientboundChangeDifficultyPacket(Difficulty.HARD, true));
        write("respawn_nether", "respawn", ClientboundRespawnPacket.STREAM_CODEC,
                new ClientboundRespawnPacket(spawn(BuiltinDimensionTypes.NETHER, Level.NETHER, 32), (byte) 3));
        write("respawn_end", "respawn", ClientboundRespawnPacket.STREAM_CODEC,
                new ClientboundRespawnPacket(spawn(BuiltinDimensionTypes.END, Level.END, 0), (byte) 0));
        write("login", "login", ClientboundLoginPacket.STREAM_CODEC, new ClientboundLoginPacket(300, false,
                Set.of(Level.OVERWORLD), 20, 8, 6, false, true, false,
                spawn(BuiltinDimensionTypes.OVERWORLD, Level.OVERWORLD, 63), false, false));

        var bell = BuiltInRegistries.SOUND_EVENT.wrapAsHolder(net.minecraft.sounds.SoundEvents.BELL_BLOCK);
        var direct = Holder.direct(net.minecraft.sounds.SoundEvent.createFixedRangeEvent(Identifier.parse("other:hum"), 24));
        write("sound", "sound", ClientboundSoundPacket.STREAM_CODEC,
                new ClientboundSoundPacket(bell, SoundSource.HOSTILE, 1.5, -60.25, -2.5, 0.75f, 1.25f, 99L));
        write("sound_direct", "sound", ClientboundSoundPacket.STREAM_CODEC,
                new ClientboundSoundPacket(direct, SoundSource.UI, 1.5, -60.25, -2.5, 0.75f, 1.25f, 99L));
        write("sound_entity", "sound_entity", ClientboundSoundEntityPacket.STREAM_CODEC,
                make(ClientboundSoundEntityPacket.class, bell, SoundSource.PLAYERS, 300, 0.75f, 1.25f, 99L));

        byte[] dim = new byte[2048], bright = new byte[2048];
        dim[0] = 0x31; // the first block has 1, the next one in x has 3
        dim[2047] = (byte) 0xe5; // the last one has 14
        java.util.Arrays.fill(bright, (byte) 0xff);
        BitSet sky = new BitSet(), block = new BitSet(), noSky = new BitSet(), noBlock = new BitSet();
        sky.set(5);
        sky.set(25);
        block.set(4);
        noSky.set(1, 5);
        noBlock.set(0, 3);
        write("light", "light_update", ClientboundLightUpdatePacket.STREAM_CODEC, new ClientboundLightUpdatePacket(-3, 7,
                new ClientboundLightUpdatePacketData(sky, block, noSky, noBlock, List.of(dim, bright), List.of(dim))));

        // One section is all of one biome (number 3), in the other a few blocks have another one. Then one with many.
        var biomes = registries.lookupOrThrow(Registries.BIOME);
        var factory = net.minecraft.world.level.chunk.PalettedContainerFactory.create(registries);
        var sections = new net.minecraft.network.FriendlyByteBuf(Unpooled.buffer());
        for (int section = 0; section < 3; section++) {
            var container = factory.createForBiomes();
            for (int i = 0; i < 4096; i++) {
                container.set(i & 15, i >> 8, i >> 4 & 15, biomes.get(section == 2 ? i % 68 : 3).orElseThrow());
            }
            if (section == 1) {
                container.set(1, 2, 3, biomes.get(5).orElseThrow());
                container.set(15, 15, 15, biomes.get(67).orElseThrow());
            }
            container.write(sections);
        }
        write("biomes", "chunks_biomes", ClientboundChunksBiomesPacket.STREAM_CODEC, new ClientboundChunksBiomesPacket(List.of(
                new ClientboundChunksBiomesPacket.ChunkBiomeData(new ChunkPos(-3, 7), ByteBufUtil.getBytes(sections)))));
        var border = new WorldBorder();
        border.setCenter(10.5, -20.5);
        border.lerpSizeBetween(500, 100, 300, 0);
        border.setAbsoluteMaxSize(29999984);
        border.setWarningBlocks(5);
        border.setWarningTime(15);
        write("border", "initialize_border", ClientboundInitializeBorderPacket.STREAM_CODEC, new ClientboundInitializeBorderPacket(border));
        write("border_center", "set_border_center", ClientboundSetBorderCenterPacket.STREAM_CODEC, new ClientboundSetBorderCenterPacket(border));
        write("border_lerp", "set_border_lerp_size", ClientboundSetBorderLerpSizePacket.STREAM_CODEC, new ClientboundSetBorderLerpSizePacket(border));
        write("border_delay", "set_border_warning_delay", ClientboundSetBorderWarningDelayPacket.STREAM_CODEC, new ClientboundSetBorderWarningDelayPacket(border));
        write("border_distance", "set_border_warning_distance", ClientboundSetBorderWarningDistancePacket.STREAM_CODEC, new ClientboundSetBorderWarningDistancePacket(border));
        border.setSize(250);
        write("border_size", "set_border_size", ClientboundSetBorderSizePacket.STREAM_CODEC, new ClientboundSetBorderSizePacket(border));

        var center = new Vec3(1.5, 64, -2.5);
        write("explosion", "explode", ClientboundExplodePacket.STREAM_CODEC, new ClientboundExplodePacket(center, 3.5f, 12,
                Optional.of(ParticleTypes.EXPLOSION), Optional.of(bell),
                WeightedList.of(new ExplosionParticleInfo(ParticleTypes.POOF, 0.5f, 1f), new ExplosionParticleInfo(ParticleTypes.SMOKE, 1f, 2f))));
        write("explosion_quiet", "explode", ClientboundExplodePacket.STREAM_CODEC, new ClientboundExplodePacket(center, 3.5f, 12,
                Optional.empty(), Optional.empty(), WeightedList.of()));
        write("cooldown", "cooldown", ClientboundCooldownPacket.STREAM_CODEC,
                new ClientboundCooldownPacket(Identifier.withDefaultNamespace("ender_pearl"), 200));
        write("entity_event", "entity_event", ClientboundEntityEventPacket.STREAM_CODEC,
                make(ClientboundEntityEventPacket.class, 300, (byte) 35));

        var enchanted = new ItemStack(Items.DIAMOND_SWORD);
        var enchantments = new ItemEnchantments.Mutable(ItemEnchantments.EMPTY);
        enchantments.set(enchantment(Enchantments.SHARPNESS), 5);
        enchantments.set(enchantment(Enchantments.UNBREAKING), 3);
        enchanted.set(DataComponents.ENCHANTMENTS, enchantments.toImmutable());
        var offers = new MerchantOffers();
        offers.add(new MerchantOffer(new ItemCost(Items.EMERALD, 10), Optional.of(new ItemCost(Items.BOOK)), enchanted, 1, 12, 15, 0.2f, 3));
        offers.get(0).setSpecialPriceDiff(-2);
        var potion = net.minecraft.core.component.DataComponentExactPredicate.builder()
                .expect(DataComponents.POTION_CONTENTS, new PotionContents(Potions.WATER)).build();
        offers.add(new MerchantOffer(new ItemCost(BuiltInRegistries.ITEM.wrapAsHolder(Items.POTION), 1, potion), Optional.empty(),
                new ItemStack(Items.EMERALD, 2), 16, 16, 2, 0.05f, 0));
        write("offers", "merchant_offers", ClientboundMerchantOffersPacket.STREAM_CODEC,
                new ClientboundMerchantOffersPacket(3, offers, 2, 70, true, false));

        write("editor_back", "open_sign_editor", ClientboundOpenSignEditorPacket.STREAM_CODEC,
                new ClientboundOpenSignEditorPacket(cell, SignTextSlot.BACK));
        write("editor_front", "open_sign_editor", ClientboundOpenSignEditorPacket.STREAM_CODEC,
                new ClientboundOpenSignEditorPacket(cell, SignTextSlot.FRONT));
        var data = new CompoundTag();
        data.putInt("Level", 4);
        write("block_data", "block_entity_data", ClientboundBlockEntityDataPacket.STREAM_CODEC,
                make(ClientboundBlockEntityDataPacket.class, cell, BlockEntityTypes.BEACON, data));
        write("vehicle_moved", "move_vehicle", ClientboundMoveVehiclePacket.STREAM_CODEC,
                new ClientboundMoveVehiclePacket(PositionAndRotation.of(center, 90, 30)));
        write("spawn", "set_default_spawn_position", ClientboundSetDefaultSpawnPositionPacket.STREAM_CODEC,
                new ClientboundSetDefaultSpawnPositionPacket(LevelData.RespawnData.of(Level.NETHER, cell, 90, 30)));
        write("level_event", "level_event", ClientboundLevelEventPacket.STREAM_CODEC,
                new ClientboundLevelEventPacket(2001, cell, 9, false));
        write("block_event", "block_event", ClientboundBlockEventPacket.STREAM_CODEC,
                new ClientboundBlockEventPacket(cell, Blocks.CHEST, 1, 2));

        // Stacks with data, each as what the bot has on the cursor.
        write("stack_enchanted", "set_cursor_item", ItemStack.OPTIONAL_STREAM_CODEC, enchanted);
        var book = new ItemStack(Items.ENCHANTED_BOOK);
        book.set(DataComponents.STORED_ENCHANTMENTS, enchantments.toImmutable());
        write("stack_book", "set_cursor_item", ItemStack.OPTIONAL_STREAM_CODEC, book);
        write("stack_potion", "set_cursor_item", ItemStack.OPTIONAL_STREAM_CODEC,
                PotionContents.createItemStack(Items.SPLASH_POTION, Potions.STRONG_HEALING));
        var crossbow = new ItemStack(Items.CROSSBOW);
        crossbow.set(DataComponents.CHARGED_PROJECTILES, new ChargedProjectiles(List.of(new ItemStackTemplate(Items.ARROW))));
        write("stack_crossbow", "set_cursor_item", ItemStack.OPTIONAL_STREAM_CODEC, crossbow);
        var bundle = new ItemStack(Items.BUNDLE);
        bundle.set(DataComponents.BUNDLE_CONTENTS,
                new BundleContents(List.of(new ItemStackTemplate(Items.APPLE, 3), new ItemStackTemplate(Items.STICK, 2))));
        write("stack_bundle", "set_cursor_item", ItemStack.OPTIONAL_STREAM_CODEC, bundle);

        var usual = registries.lookupOrThrow(Registries.DAMAGE_TYPE);
        var things = new ItemStack(Items.STICK);
        things.set(DataComponents.SUSPICIOUS_STEW_EFFECTS, new SuspiciousStewEffects(List.of(
                new SuspiciousStewEffects.Entry(MobEffects.POISON, 120), new SuspiciousStewEffects.Entry(MobEffects.SPEED, 80))));
        things.set(DataComponents.OMINOUS_BOTTLE_AMPLIFIER, new OminousBottleAmplifier(3));
        things.set(DataComponents.POTION_DURATION_SCALE, 0.5f);
        things.set(DataComponents.POTION_CONTENTS, new PotionContents(Optional.of(Potions.LONG_SWIFTNESS), Optional.of(0x112233),
                List.of(new MobEffectInstance(MobEffects.HASTE, 300, 2), new MobEffectInstance(MobEffects.POISON, -1, 0)), Optional.empty()));
        var bee = new CompoundTag();
        bee.putInt("Age", 7);
        things.set(DataComponents.BEES, new Bees(List.of(new BeehiveBlockEntity.Occupant(TypedEntityData.of(EntityTypes.BEE, bee), 11, 2400))));
        things.set(DataComponents.BLOCK_STATE, new BlockItemStateProperties(java.util.Map.of("honey_level", "5")));
        things.set(DataComponents.BUCKET_ENTITY_DATA, CustomData.of(bee));
        things.set(DataComponents.ENTITY_DATA, TypedEntityData.of(EntityTypes.OAK_BOAT, bee));
        things.set(DataComponents.BLOCK_ENTITY_DATA, TypedEntityData.of(BlockEntityTypes.BEACON, data));
        things.set(DataComponents.DAMAGE_TYPE, usual.getOrThrow(net.minecraft.world.damagesource.DamageTypes.CACTUS));
        things.set(DataComponents.MOB_VISIBILITY, new MobVisibility(HolderSet.direct(
                BuiltInRegistries.ENTITY_TYPE.wrapAsHolder(EntityTypes.ZOMBIE), BuiltInRegistries.ENTITY_TYPE.wrapAsHolder(EntityTypes.PIG)), 0.25f));
        things.set(DataComponents.VILLAGER_FOOD, new VillagerFood(6));
        things.set(DataComponents.INSTRUMENT, new InstrumentComponent(registries.lookupOrThrow(Registries.INSTRUMENT)
                .getOrThrow(Instruments.SEEK_GOAT_HORN)));
        things.set(DataComponents.TOOL, new Tool(List.of(), 1.5f, 2, false));
        things.set(DataComponents.DYE, DyeColor.LIME);
        write("stack_things", "set_cursor_item", ItemStack.OPTIONAL_STREAM_CODEC, things);

        // What the server tells before the game about its own registries.
        var wanted = Set.of(Registries.DIMENSION_TYPE, Registries.ENCHANTMENT, Registries.BIOME, Registries.DAMAGE_TYPE,
                Registries.INSTRUMENT);
        List<ClientboundRegistryDataPacket> packets = new ArrayList<>();
        RegistrySynchronization.packRegistries(registries.createSerializationContext(NbtOps.INSTANCE), registries, Set.of(),
                (key, entries) -> {
                    if (wanted.contains(key)) {
                        List<RegistrySynchronization.PackedRegistryEntry> some = new ArrayList<>();
                        for (var entry : entries) { // names of all, but not all the data: they are long
                            var isWhole = key.equals(Registries.DIMENSION_TYPE) || some.size() < 2;
                            some.add(new RegistrySynchronization.PackedRegistryEntry(entry.id(),
                                    isWhole ? entry.data().map(Packets::ordered) : Optional.empty()));
                        }
                        packets.add(new ClientboundRegistryDataPacket(key, some));
                    }
                });
        for (var packet : packets) {
            write("registry_" + packet.registry().identifier().getPath().replace('/', '_'), "registry_data",
                    ClientboundRegistryDataPacket.STREAM_CODEC, packet);
        }
        for (var effect : List.of(MobEffects.POISON)) {
            write("effect", "update_mob_effect", ClientboundUpdateMobEffectPacket.STREAM_CODEC, new ClientboundUpdateMobEffectPacket(300,
                    new MobEffectInstance(effect, 200, 1), false));
        }
    }

    static void names(PrintWriter w, String kind, Registry<?> registry) {
        for (var name : registry) {
            w.println(kind + " " + idOf(registry, name));
        }
    }

    static <T> T value(EnvironmentAttributeMap map, EnvironmentAttribute<T> attribute) {
        return map.applyModifier(attribute, attribute.defaultValue());
    }

    static String bed(EnvironmentAttributeMap map, EnvironmentAttribute<BedRule> attribute) {
        var rule = value(map, attribute);
        return String.format("{\"can_sleep\":\"%s\",\"can_set_spawn\":\"%s\",\"explodes\":%s,\"breaks_after\":%s}",
                rule.canSleep().getSerializedName(), rule.canSetSpawn().getSerializedName(), rule.destroyOnUse(),
                rule.destroyOnLeave());
    }

    @SuppressWarnings({"unchecked", "rawtypes"})
    static String idOf(Registry registry, Object value) {
        return registry.getId(value) + " " + registry.getKey(value).toString();
    }

    public static void main(String[] args) throws Exception {
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        registries = registries();
        BuiltInRegistries.DATA_COMPONENT_INITIALIZERS.build(registries).forEach(p -> p.apply());
        try (PrintWriter w = new PrintWriter(args[0], "UTF-8")) {
            out = w;
            serverbound();
            clientbound();
        }
        try (PrintWriter w = new PrintWriter(args[1], "UTF-8")) {
            names(w, "sound", BuiltInRegistries.SOUND_EVENT);
            for (var source : SoundSource.values()) {
                w.println("sound_source " + source.ordinal() + " " + source.getName());
            }
            names(w, "block_entity", BuiltInRegistries.BLOCK_ENTITY_TYPE);
            for (var potion : BuiltInRegistries.POTION) {
                List<String> effects = new ArrayList<>();
                for (var effect : potion.getEffects()) {
                    effects.add(String.format("[\"%s\",%d,%d]", effect.getEffect().unwrapKey().orElseThrow().identifier().getPath(),
                            effect.getAmplifier(), effect.getDuration()));
                }
                w.println("potion " + idOf(BuiltInRegistries.POTION, potion) + " [" + String.join(",", effects) + "]");
            }
            for (var entry : registries.lookupOrThrow(Registries.DIMENSION_TYPE).listElements().toList()) {
                var a = entry.value().attributes();
                w.println("dimension " + entry.key().identifier() + " {\"bed\":" + bed(a, EnvironmentAttributes.BED_RULE)
                        + ",\"straw_bed\":" + bed(a, EnvironmentAttributes.STRAW_BED_RULE)
                        + ",\"anchor_works\":" + value(a, EnvironmentAttributes.RESPAWN_ANCHOR_WORKS)
                        + ",\"can_start_raid\":" + value(a, EnvironmentAttributes.CAN_START_RAID) + "}");
            }
        }
        System.exit(0);
    }
}
