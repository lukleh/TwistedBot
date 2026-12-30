# What the bot can do

Everything in Minecraft 26.4.1 that a player can do or meet. Made by `tools/minecraft_data/checklist.py` from the official server; do not edit it here.

Done means that a test on the official server shows it. Things that work alike share a line. A line with *first* is needed to live alone for three days.

| | done | to do | left out |
|---|---:|---:|---:|
| Breaking blocks, by the tool | 6 | 3 | 1 |
| Placing blocks, by how they turn and join | 9 | 87 | 9 |
| Using a block | 3 | 42 | 7 |
| Using an item on a block | 0 | 44 | 2 |
| Using an item | 0 | 25 | 2 |
| What else items do, by their data | 2 | 47 | 7 |
| Using an entity | 0 | 51 | 2 |
| Living with entities: hit, avoid, follow | 0 | 8 | 0 |
| Windows | 0 | 26 | 0 |
| Recipes, by type | 0 | 22 | 0 |
| Blocks that act on who touches them | 2 | 34 | 0 |
| Blocks that react to a hit or a projectile | 0 | 14 | 0 |
| Blocks that give a redstone signal | 0 | 17 | 0 |
| Effects | 0 | 39 | 2 |
| Kinds of damage | 0 | 49 | 2 |
| Enchantments | 0 | 43 | 0 |
| What a client can tell the server | 10 | 40 | 19 |
| **All** | **32** | **591** | **53** |

## Breaking blocks, by the tool

- [x] any tool: bamboo_sapling, beacon, black_bed, black_candle and 181 more *first*
- [ ] any tool, drops nothing without it: cobweb
- [x] at once: acacia_sapling, air, allium, attached_melon_stem and 181 more *first*
- [x] axe: acacia_button, acacia_door, acacia_fence, acacia_fence_gate and 300 more
- [ ] cannot be broken: barrier, bedrock, chain_command_block, command_block and 11 more (left out: cannot be broken without creative mode)
- [x] hoe: acacia_leaves, azalea_leaves, birch_leaves, calibrated_sculk_sensor and 29 more *first*
- [ ] pickaxe: activator_rail, amethyst_cluster, bell, black_shulker_box and 80 more *first*
- [x] pickaxe, drops nothing without it: amethyst_block, ancient_debris, andesite, andesite_slab and 460 more *first*
- [x] shovel: black_concrete_powder, blue_concrete_powder, brown_concrete_powder, clay and 30 more *first*
- [ ] shovel, drops nothing without it: snow, snow_block, snow_brick_slab, snow_brick_stairs and 2 more

## Placing blocks, by how they turn and join

- [ ] anvil: anvil, chipped_anvil, damaged_anvil
- [ ] bamboo stalk: bamboo
- [ ] banner: black_banner, blue_banner, brown_banner, cyan_banner and 12 more
- [ ] barrel
- [ ] barrier (left out: only an operator or creative mode)
- [ ] base coral plant type: brain_coral, brain_coral_fan, bubble_coral, bubble_coral_fan and 16 more
- [ ] base rail: activator_rail, detector_rail, powered_rail, rail
- [x] bed: black_bed, blue_bed, brown_bed, cyan_bed and 13 more *first*
- [ ] beehive: bee_nest, beehive
- [ ] bell
- [ ] big dripleaf: big_dripleaf
- [x] block: acacia_planks, acacia_pressure_plate, acacia_sapling, allium and 396 more *first*
- [ ] calibrated sculk sensor: calibrated_sculk_sensor
- [ ] campfire: campfire, soul_campfire
- [ ] candle: black_candle, blue_candle, brown_candle, candle and 13 more
- [ ] carved pumpkin: carved_pumpkin, jack_o_lantern
- [ ] ceiling hanging sign: acacia_hanging_sign, bamboo_hanging_sign, birch_hanging_sign, cherry_hanging_sign and 9 more
- [ ] chain: copper_chain, exposed_copper_chain, iron_chain, oxidized_copper_chain and 5 more
- [x] chest: chest, trapped_chest *first*
- [ ] chiseled book shelf: chiseled_bookshelf
- [ ] chorus plant: chorus_plant
- [ ] cocoa: cocoa_beans
- [ ] command: chain_command_block, command_block, repeating_command_block (left out: only an operator or creative mode)
- [ ] concrete powder: black_concrete_powder, blue_concrete_powder, brown_concrete_powder, cyan_concrete_powder and 12 more
- [ ] conduit
- [ ] copper chest: copper_chest, exposed_copper_chest, oxidized_copper_chest, waxed_copper_chest and 4 more
- [ ] copper golem statue: copper_golem_statue, exposed_copper_golem_statue, oxidized_copper_golem_statue, waxed_copper_golem_statue and 4 more
- [ ] coral: brain_coral_block, bubble_coral_block, fire_coral_block, horn_coral_block and 1 more
- [ ] crafter
- [ ] creaking heart: creaking_heart
- [ ] crystal cluster: amethyst_cluster, ice_crystal, large_amethyst_bud, medium_amethyst_bud and 1 more
- [ ] decorated pot: decorated_pot
- [ ] diode: comparator
- [ ] dispenser: dispenser, dropper
- [x] door: acacia_door, bamboo_door, birch_door, cherry_door and 18 more *first*
- [ ] double plant: large_fern, lilac, peony, pitcher_plant and 3 more
- [ ] dried ghast: dried_ghast
- [ ] end portal frame: end_portal_frame (left out: only an operator or creative mode)
- [ ] end rod: end_rod
- [ ] ender chest: ender_chest
- [ ] face attached horizontal directional: acacia_button, bamboo_button, birch_button, cherry_button and 13 more
- [ ] farmland (left out: only an operator or creative mode)
- [x] fence: acacia_fence, bamboo_fence, birch_fence, cherry_fence and 10 more
- [ ] fence gate: acacia_fence_gate, bamboo_fence_gate, birch_fence_gate, cherry_fence_gate and 9 more
- [ ] flower bed: pink_petals, wildflowers
- [x] furnace: blast_furnace, furnace, smoker *first*
- [ ] glazed terracotta: black_glazed_terracotta, blue_glazed_terracotta, brown_glazed_terracotta, cyan_glazed_terracotta and 12 more
- [ ] growing plant head: glow_berries, twisting_vines, weeping_vines
- [ ] hanging roots: hanging_roots
- [ ] heavy core: heavy_core
- [ ] hopper
- [ ] huge mushroom: brown_mushroom_block, mushroom_stem, red_mushroom_block
- [ ] icicle
- [ ] infested rotated pillar: infested_deepslate (left out: only an operator or creative mode)
- [ ] iron bars: black_stained_glass_pane, blue_stained_glass_pane, brown_stained_glass_pane, copper_bars and 22 more
- [ ] jigsaw (left out: only an operator or creative mode)
- [ ] jukebox
- [ ] kelp
- [ ] ladder
- [ ] lantern: copper_lantern, exposed_copper_lantern, lantern, oxidized_copper_lantern and 6 more
- [ ] leaf litter: leaf_litter
- [ ] leaves: acacia_leaves, azalea_leaves, birch_leaves, cherry_leaves and 10 more
- [ ] lectern
- [ ] lightning rod: exposed_lightning_rod, lightning_rod, oxidized_lightning_rod, waxed_exposed_lightning_rod and 4 more
- [ ] loom
- [ ] mangrove propagule: mangrove_propagule
- [ ] mangrove roots: mangrove_roots
- [ ] mossy carpet: pale_moss_carpet
- [ ] multiface: glow_lichen, resin_clump, sculk_vein
- [ ] note: note_block
- [ ] observer
- [ ] path: dirt_path (left out: only an operator or creative mode)
- [ ] piston base: piston, sticky_piston
- [ ] pitcher crop: pitcher_pod
- [ ] potent sulfur: potent_sulfur
- [ ] redstone lamp: redstone_lamp
- [ ] redstone wire: redstone
- [ ] repeater
- [x] rotated pillar: acacia_log, acacia_wood, bamboo_block, basalt and 58 more *first*
- [ ] scaffolding
- [ ] sculk sensor: sculk_sensor
- [ ] sculk shrieker: sculk_shrieker
- [ ] sea pickle: sea_pickle
- [ ] seagrass
- [ ] shelf: acacia_shelf, bamboo_shelf, birch_shelf, cherry_shelf and 9 more
- [ ] shelf mushroom: shelf_mushroom
- [ ] shulker box: black_shulker_box, blue_shulker_box, brown_shulker_box, cyan_shulker_box and 13 more
- [ ] skull: creeper_head, dragon_head, piglin_head, player_head and 3 more
- [x] slab: acacia_slab, andesite_slab, bamboo_mosaic_slab, bamboo_slab and 102 more
- [ ] small dripleaf: small_dripleaf
- [ ] snow layer: snow
- [ ] snowy: grass_block, mycelium, podzol
- [ ] speleothem: pointed_dripstone, sulfur_spike
- [x] stair: acacia_stairs, andesite_stairs, bamboo_mosaic_stairs, bamboo_stairs and 98 more
- [ ] standing sign: acacia_sign, bamboo_sign, birch_sign, cherry_sign and 9 more
- [ ] stonecutter
- [ ] test: test_block (left out: only an operator or creative mode)
- [ ] trap door: acacia_trapdoor, bamboo_trapdoor, birch_trapdoor, cherry_trapdoor and 18 more
- [ ] trip wire: string
- [ ] trip wire hook: tripwire_hook
- [ ] turtle egg: turtle_egg
- [ ] vault (left out: only an operator or creative mode)
- [ ] vine
- [ ] wall: andesite_wall, blackstone_wall, brick_wall, calcite_wall and 33 more
- [ ] waterlogged transparent: copper_grate, exposed_copper_grate, oxidized_copper_grate, waxed_copper_grate and 4 more

## Using a block

- [ ] anvil: anvil, chipped_anvil, damaged_anvil
- [ ] barrel
- [ ] beacon
- [ ] bed: black_bed, blue_bed, brown_bed, cyan_bed and 13 more *first*
- [ ] bell
- [ ] brewing stand: brewing_stand
- [ ] button: acacia_button, bamboo_button, birch_button, cherry_button and 11 more
- [ ] cake
- [ ] candle cake: black_candle_cake, blue_candle_cake, brown_candle_cake, candle_cake and 13 more
- [ ] cartography table: cartography_table
- [ ] cave vines: cave_vines
- [ ] cave vines plant: cave_vines_plant
- [ ] chest: chest, copper_chest, exposed_copper_chest, oxidized_copper_chest and 6 more *first*
- [ ] chiseled book shelf: chiseled_bookshelf
- [ ] command: chain_command_block, command_block, repeating_command_block (left out: only an operator or creative mode)
- [ ] comparator
- [ ] composter
- [ ] crafter
- [ ] crafting table: crafting_table *first*
- [ ] daylight detector: daylight_detector
- [ ] decorated pot: decorated_pot
- [ ] dispenser: dispenser, dropper
- [x] door: acacia_door, bamboo_door, birch_door, cherry_door and 18 more *first*
- [ ] dragon egg: dragon_egg
- [ ] enchanting table: enchanting_table
- [ ] ender chest: ender_chest
- [ ] fence: acacia_fence, bamboo_fence, birch_fence, cherry_fence and 10 more
- [x] fence gate: acacia_fence_gate, bamboo_fence_gate, birch_fence_gate, cherry_fence_gate and 9 more
- [ ] flower pot: flower_pot, potted_acacia_sapling, potted_allium, potted_azalea_bush and 36 more
- [ ] furnace: blast_furnace, furnace, smoker *first*
- [ ] grindstone
- [ ] hopper
- [ ] jigsaw (left out: only an operator or creative mode)
- [ ] jukebox
- [ ] lectern
- [ ] lever
- [ ] light (left out: only an operator or creative mode)
- [ ] loom
- [ ] moving piston: moving_piston (left out: a piston moves it, nothing to use)
- [ ] note: note_block
- [ ] redstone wire: redstone_wire
- [ ] repeater
- [ ] respawn anchor: respawn_anchor
- [ ] shulker box: black_shulker_box, blue_shulker_box, brown_shulker_box, cyan_shulker_box and 13 more
- [ ] sign: acacia_hanging_sign, acacia_sign, acacia_wall_hanging_sign, acacia_wall_sign and 48 more
- [ ] smithing table: smithing_table
- [ ] stonecutter
- [ ] structure: structure_block (left out: only an operator or creative mode)
- [ ] sweet berry bush: sweet_berry_bush
- [ ] test: test_block (left out: only an operator or creative mode)
- [ ] test instance: test_instance_block (left out: only an operator or creative mode)
- [x] trap door: acacia_trapdoor, bamboo_trapdoor, birch_trapdoor, cherry_trapdoor and 18 more

## Using an item on a block

- [ ] armor stand: armor_stand
- [ ] beehive: bee_nest, beehive
- [ ] bone meal: bone_meal *first*
- [ ] brush
- [ ] cake
- [ ] campfire: campfire, soul_campfire
- [ ] candle: black_candle, blue_candle, brown_candle, candle and 13 more
- [ ] candle cake: black_candle_cake, blue_candle_cake, brown_candle_cake, candle_cake and 13 more
- [ ] cauldron: cauldron, lava_cauldron, powder_snow_cauldron, water_cauldron
- [ ] ceiling hanging sign: acacia_hanging_sign, bamboo_hanging_sign, birch_hanging_sign, cherry_hanging_sign and 9 more
- [ ] chiseled book shelf: chiseled_bookshelf
- [ ] compass
- [ ] composter
- [ ] copper golem statue: waxed_copper_golem_statue, waxed_exposed_copper_golem_statue, waxed_oxidized_copper_golem_statue, waxed_weathered_copper_golem_statue
- [ ] cushion: black_cushion, blue_cushion, brown_cushion, cyan_cushion and 12 more
- [ ] debug stick: debug_stick (left out: only an operator or creative mode)
- [ ] decorated pot: decorated_pot
- [ ] end crystal: end_crystal
- [ ] ender eye: ender_eye
- [ ] fire charge: fire_charge
- [ ] firework rocket: firework_rocket
- [ ] flint and steel: flint_and_steel
- [ ] flower pot: flower_pot, potted_acacia_sapling, potted_allium, potted_azalea_bush and 36 more
- [ ] hanging entity: glow_item_frame, item_frame, painting
- [ ] honeycomb
- [ ] jukebox
- [ ] lead
- [ ] lectern
- [ ] map: abandoned_camp_map, buried_ancient_city_map, buried_mineshaft_map, buried_treasure_map and 13 more
- [ ] minecart: chest_minecart, command_block_minecart, furnace_minecart, hopper_minecart and 2 more
- [ ] note: note_block
- [ ] place on fluid block: frogspawn, lily_pad
- [ ] potion: lingering_potion, potion, splash_potion
- [ ] pumpkin
- [ ] red stone ore: deepslate_redstone_ore, redstone_ore
- [ ] respawn anchor: respawn_anchor
- [ ] shears
- [ ] shelf: acacia_shelf, bamboo_shelf, birch_shelf, cherry_shelf and 9 more
- [ ] sign: acacia_sign, acacia_wall_sign, bamboo_sign, bamboo_wall_sign and 22 more
- [ ] solid bucket: powder_snow_bucket
- [ ] spawn egg: allay_spawn_egg, armadillo_spawn_egg, axolotl_spawn_egg, bat_spawn_egg and 85 more (left out: only an operator or creative mode)
- [ ] sweet berry bush: sweet_berry_bush
- [ ] tnt
- [ ] vault
- [ ] wall hanging sign: acacia_wall_hanging_sign, bamboo_wall_hanging_sign, birch_wall_hanging_sign, cherry_wall_hanging_sign and 9 more
- [ ] weathering copper golem statue: copper_golem_statue, exposed_copper_golem_statue, oxidized_copper_golem_statue, weathered_copper_golem_statue

## Using an item

- [ ] boat: acacia_boat, acacia_chest_boat, bamboo_chest_raft, bamboo_raft and 18 more
- [ ] bottle: glass_bottle
- [ ] bow
- [ ] bucket: axolotl_bucket, bucket, cod_bucket, lava_bucket and 6 more
- [ ] bundle: black_bundle, blue_bundle, brown_bundle, bundle and 13 more
- [ ] crossbow
- [ ] egg: blue_egg, brown_egg, egg
- [ ] empty map: map
- [ ] ender eye: ender_eye
- [ ] enderpearl: ender_pearl
- [ ] experience bottle: experience_bottle
- [ ] firework rocket: firework_rocket
- [ ] fishing rod: fishing_rod
- [ ] food on astick: carrot_on_a_stick, warped_fungus_on_a_stick
- [ ] ice ball: ice_ball
- [ ] instrument: goat_horn
- [ ] knowledge book: knowledge_book (left out: only an operator or creative mode)
- [ ] lingering potion: lingering_potion
- [ ] place on fluid block: frogspawn, lily_pad
- [ ] snowball
- [ ] spawn egg: allay_spawn_egg, armadillo_spawn_egg, axolotl_spawn_egg, bat_spawn_egg and 85 more (left out: only an operator or creative mode)
- [ ] splash potion: splash_potion
- [ ] spyglass
- [ ] trident
- [ ] wind charge: wind_charge
- [ ] writable book: writable_book
- [ ] written book: written_book

## What else items do, by their data

- [ ] attack range: copper_spear, diamond_spear, golden_spear, iron_spear and 3 more
- [ ] banner patterns: black_banner, blue_banner, brown_banner, cyan_banner and 13 more (left out: only how it looks)
- [ ] bees: bee_nest, beehive
- [ ] block state: bee_nest, beehive, copper_golem_statue, exposed_copper_golem_statue and 8 more
- [ ] block transformer: copper_axe, copper_hoe, copper_shovel, diamond_axe and 17 more
- [ ] blocks attacks: shield
- [ ] brewing fuel: blaze_powder
- [ ] bucket entity data: axolotl_bucket, cod_bucket, pufferfish_bucket, salmon_bucket and 3 more
- [ ] bundle contents: black_bundle, blue_bundle, brown_bundle, bundle and 13 more
- [ ] charged projectiles: crossbow
- [ ] chicken/variant: blue_egg, brown_egg, egg
- [ ] compostable: acacia_leaves, acacia_sapling, allium, apple and 118 more
- [ ] consumable: apple, baked_potato, beef, beetroot and 39 more *first*
- [x] container: acacia_shelf, bamboo_shelf, barrel, birch_shelf and 41 more
- [ ] cooking fuel: acacia_boat, acacia_button, acacia_chest_boat, acacia_door and 343 more *first*
- [ ] cushion/color: black_cushion, blue_cushion, brown_cushion, cyan_cushion and 12 more (left out: only how it looks)
- [ ] damage: bow, brush, carrot_on_a_stick, chainmail_boots and 80 more *first*
- [ ] damage resistant: ancient_debris, nether_star, netherite_axe, netherite_block and 13 more
- [ ] damage type: copper_spear, diamond_spear, golden_spear, iron_spear and 3 more
- [ ] death protection: totem_of_undying
- [ ] debug stick state: debug_stick (left out: only an operator or creative mode)
- [ ] dye: black_dye, blue_dye, brown_dye, cyan_dye and 12 more
- [ ] enchantable: book, bow, chainmail_boots, chainmail_chestplate and 73 more
- [ ] enchantment glint override: debug_stick, enchanted_book, enchanted_golden_apple, end_crystal and 3 more (left out: only how it looks)
- [ ] entity data: acacia_boat, acacia_chest_boat, allay_spawn_egg, armadillo_spawn_egg and 113 more
- [ ] equippable: black_carpet, black_harness, blue_carpet, blue_harness and 80 more
- [ ] fireworks: firework_rocket
- [ ] food: apple, baked_potato, beef, beetroot and 40 more *first*
- [ ] glider: elytra
- [ ] instrument: goat_horn
- [ ] jukebox playable: music_disc_11, music_disc_13, music_disc_5, music_disc_blocks and 19 more
- [ ] kinetic weapon: copper_spear, diamond_spear, golden_spear, iron_spear and 3 more
- [ ] map decorations: abandoned_camp_map, buried_ancient_city_map, buried_mineshaft_map, buried_treasure_map and 13 more (left out: only how it looks)
- [ ] max damage: bow, brush, carrot_on_a_stick, chainmail_boots and 80 more *first*
- [ ] minimum attack charge: copper_spear, diamond_spear, golden_spear, iron_spear and 3 more
- [ ] mob visibility: creeper_head, piglin_head, skeleton_skull, zombie_head
- [ ] ominous bottle amplifier: ominous_bottle
- [ ] piercing weapon: copper_spear, diamond_spear, golden_spear, iron_spear and 3 more
- [ ] pot decorations: decorated_pot (left out: only how it looks)
- [ ] potion contents: lingering_potion, potion, splash_potion, tipped_arrow
- [ ] potion duration scale: lingering_potion, tipped_arrow
- [ ] provides banner patterns: bordure_indented_banner_pattern, creeper_banner_pattern, field_masoned_banner_pattern, flow_banner_pattern and 6 more
- [ ] provides pottery pattern: angler_pottery_sherd, archer_pottery_sherd, arms_up_pottery_sherd, blade_pottery_sherd and 19 more
- [ ] provides trim material: amethyst_shard, copper_ingot, diamond, emerald and 7 more
- [ ] recipes: knowledge_book (left out: only an operator or creative mode)
- [ ] repairable: chainmail_boots, chainmail_chestplate, chainmail_helmet, chainmail_leggings and 71 more
- [ ] sign text back: acacia_hanging_sign, acacia_sign, bamboo_hanging_sign, bamboo_sign and 22 more
- [ ] sign text front: acacia_hanging_sign, acacia_sign, bamboo_hanging_sign, bamboo_sign and 22 more
- [ ] stored enchantments: enchanted_book
- [ ] suspicious stew effects: suspicious_stew
- [x] tool: copper_axe, copper_hoe, copper_pickaxe, copper_shovel and 34 more *first*
- [ ] use cooldown: chorus_fruit, ender_pearl, wind_charge
- [ ] use remainder: beetroot_soup, honey_bottle, milk_bucket, mushroom_stew and 3 more
- [ ] villager food: beetroot, bread, carrot, potato
- [ ] weapon: copper_axe, copper_hoe, copper_pickaxe, copper_shovel and 40 more *first*
- [ ] writable book content: writable_book

## Using an entity

- [ ] ageable mob: glow_squid, magma_cube, slime, squid
- [ ] allay
- [ ] animal: chicken, fox, frog, polar_bear and 2 more
- [ ] armadillo
- [ ] armor stand: armor_stand
- [ ] axolotl
- [ ] bee
- [ ] boat: acacia_boat, bamboo_raft, birch_boat, cherry_boat and 7 more
- [ ] bogged
- [ ] camel: camel, camel_husk
- [ ] camel husk: camel_husk
- [ ] cat
- [ ] chest boat: acacia_chest_boat, bamboo_chest_raft, birch_chest_boat, cherry_chest_boat and 7 more
- [ ] chested horse: donkey, llama, mule, trader_llama
- [ ] copper golem: copper_golem
- [ ] cow
- [ ] creeper
- [ ] cushion
- [ ] dolphin
- [ ] fish: cod, pufferfish, salmon, tropical_fish
- [ ] goat
- [ ] happy ghast: happy_ghast
- [ ] hoglin
- [ ] horse
- [ ] interaction (left out: only an operator or creative mode)
- [ ] iron golem: iron_golem
- [ ] item frame: glow_item_frame, item_frame
- [ ] leash fence knot: leash_knot
- [ ] minecart
- [ ] minecart chest: chest_minecart
- [ ] minecart command: command_block_minecart (left out: only an operator or creative mode)
- [ ] minecart container: hopper_minecart
- [ ] minecart furnace: furnace_minecart
- [ ] mushroom cow: mooshroom
- [ ] name tag: name_tag
- [ ] nautilus: nautilus, zombie_nautilus
- [ ] ocelot
- [ ] panda
- [ ] parrot
- [ ] pig
- [ ] piglin
- [ ] sheep
- [ ] skeleton horse: skeleton_horse
- [ ] sniffer
- [ ] snow golem: snow_golem
- [ ] strider
- [ ] sulfur cube: sulfur_cube
- [ ] tadpole
- [ ] villager
- [ ] wandering trader: wandering_trader
- [ ] wolf
- [ ] zombie horse: zombie_horse
- [ ] zombie villager: zombie_villager

## Living with entities: hit, avoid, follow

- [ ] ambient: bat
- [ ] axolotls: axolotl
- [ ] creature: allay, armadillo, bee, camel and 27 more *first*
- [ ] misc: acacia_boat, acacia_chest_boat, area_effect_cloud, armor_stand and 72 more
- [ ] monster: blaze, bogged, breeze, camel_husk and 42 more *first*
- [ ] underground water creature: glow_squid
- [ ] water ambient: cod, pufferfish, salmon, tropical_fish
- [ ] water creature: dolphin, nautilus, squid

## Windows

- [ ] anvil
- [ ] beacon
- [ ] blast furnace
- [ ] brewing stand
- [ ] cartography table
- [ ] crafter 3x3
- [ ] crafting *first*
- [ ] enchantment
- [ ] furnace *first*
- [ ] generic 3x3
- [ ] generic 9x1
- [ ] generic 9x2
- [ ] generic 9x3 *first*
- [ ] generic 9x4
- [ ] generic 9x5
- [ ] generic 9x6 *first*
- [ ] grindstone
- [ ] hopper
- [ ] jukebox
- [ ] lectern
- [ ] loom
- [ ] merchant
- [ ] shulker box
- [ ] smithing
- [ ] smoker
- [ ] stonecutter

## Recipes, by type

- [ ] blasting: coal_from_blasting_coal_ore, coal_from_blasting_deepslate_coal_ore, copper_ingot_from_blasting_copper_ore, copper_ingot_from_blasting_deepslate_copper_ore and 21 more
- [ ] brewing: brewing/lingering_potion_awkward_blaze_powder, brewing/lingering_potion_awkward_breeze_rod, brewing/lingering_potion_awkward_cobweb, brewing/lingering_potion_awkward_ghast_tear and 288 more
- [ ] campfire cooking: baked_potato_from_campfire_cooking, cooked_beef_from_campfire_cooking, cooked_chicken_from_campfire_cooking, cooked_cod_from_campfire_cooking and 5 more
- [ ] crafting decorated pot: decorated_pot
- [ ] crafting dye: leather_boots_dyed, leather_chestplate_dyed, leather_helmet_dyed, leather_horse_armor_dyed and 2 more
- [ ] crafting imbue: tipped_arrow
- [ ] crafting shaped: acacia_boat, acacia_door, acacia_fence, acacia_fence_gate and 844 more *first*
- [ ] crafting shapeless: acacia_button, acacia_chest_boat, acacia_planks, andesite and 371 more *first*
- [ ] crafting special bannerduplicate: black_banner_duplicate, blue_banner_duplicate, brown_banner_duplicate, cyan_banner_duplicate and 12 more
- [ ] crafting special bookcloning: book_cloning
- [ ] crafting special firework rocket: firework_rocket
- [ ] crafting special firework star: firework_star
- [ ] crafting special firework star fade: firework_star_fade
- [ ] crafting special mapextending: map_extending
- [ ] crafting special repairitem: repair_item
- [ ] crafting special shielddecoration: shield_decoration
- [ ] crafting transmute: black_bundle, black_shulker_box, blue_bundle, blue_shulker_box and 29 more
- [ ] smelting: baked_potato, black_glazed_terracotta, blue_glazed_terracotta, brick and 69 more *first*
- [ ] smithing transform: netherite_axe_smithing, netherite_boots_smithing, netherite_chestplate_smithing, netherite_helmet_smithing and 8 more
- [ ] smithing trim: bolt_armor_trim_smithing_template_smithing_trim, coast_armor_trim_smithing_template_smithing_trim, dune_armor_trim_smithing_template_smithing_trim, eye_armor_trim_smithing_template_smithing_trim and 14 more
- [ ] smoking: baked_potato_from_smoking, cooked_beef_from_smoking, cooked_chicken_from_smoking, cooked_cod_from_smoking and 5 more
- [ ] stonecutting: andesite_slab_from_andesite_stonecutting, andesite_stairs_from_andesite_stonecutting, andesite_wall_from_andesite_stonecutting, black_concrete_slab_from_black_concrete_stonecutting and 378 more

## Blocks that act on who touches them

- [ ] base fire: fire, soul_fire
- [ ] base pressure plate: acacia_pressure_plate, bamboo_pressure_plate, birch_pressure_plate, cherry_pressure_plate and 13 more
- [ ] big dripleaf: big_dripleaf
- [ ] brittle ice: brittle_ice
- [ ] bubble column: bubble_column
- [ ] button: acacia_button, bamboo_button, birch_button, cherry_button and 11 more
- [ ] cactus
- [ ] campfire: campfire, soul_campfire
- [ ] crop: beetroots, carrots, potatoes, torchflower_crop and 1 more
- [ ] detector rail: detector_rail
- [ ] end gateway: end_gateway
- [x] end portal: end_portal
- [ ] eyeblossom: closed_eyeblossom, open_eyeblossom
- [x] farmland
- [ ] frogspawn
- [ ] hay: hay_block
- [ ] honey: honey_block
- [ ] hopper
- [ ] icicle
- [ ] lava cauldron: lava_cauldron
- [ ] layered cauldron: powder_snow_cauldron, water_cauldron
- [ ] lily pad: lily_pad
- [ ] magma: magma_block
- [ ] nether portal: nether_portal
- [ ] pitcher crop: pitcher_crop
- [ ] pointed dripstone: pointed_dripstone
- [ ] powder snow: powder_snow
- [ ] red stone ore: deepslate_redstone_ore, redstone_ore
- [ ] sculk sensor: calibrated_sculk_sensor, sculk_sensor
- [ ] sculk shrieker: sculk_shrieker
- [ ] slime: slime_block
- [ ] sweet berry bush: sweet_berry_bush
- [ ] trip wire: tripwire
- [ ] turtle egg: turtle_egg
- [ ] web: cobweb
- [ ] wither rose: wither_rose

## Blocks that react to a hit or a projectile

- [ ] amethyst: amethyst_block, budding_amethyst
- [ ] amethyst cluster: amethyst_cluster, large_amethyst_bud, medium_amethyst_bud, small_amethyst_bud
- [ ] bell
- [ ] big dripleaf: big_dripleaf
- [ ] campfire: campfire, soul_campfire
- [ ] candle: black_candle, black_candle_cake, blue_candle, blue_candle_cake and 30 more
- [ ] chorus flower: chorus_flower
- [ ] decorated pot: decorated_pot
- [ ] dragon egg: dragon_egg
- [ ] note: note_block
- [ ] red stone ore: deepslate_redstone_ore, redstone_ore
- [ ] speleothem: icicle, pointed_dripstone, sulfur_spike
- [ ] target
- [ ] tnt

## Blocks that give a redstone signal

- [ ] base pressure plate: acacia_pressure_plate, bamboo_pressure_plate, birch_pressure_plate, cherry_pressure_plate and 13 more
- [ ] button: acacia_button, bamboo_button, birch_button, cherry_button and 11 more
- [ ] daylight detector: daylight_detector
- [ ] detector rail: detector_rail
- [ ] diode: comparator, repeater
- [ ] jukebox
- [ ] lectern
- [ ] lever
- [ ] lightning rod: exposed_lightning_rod, lightning_rod, oxidized_lightning_rod, waxed_exposed_lightning_rod and 4 more
- [ ] observer
- [ ] powered: redstone_block
- [ ] redstone torch: redstone_torch, redstone_wall_torch
- [ ] redstone wire: redstone_wire
- [ ] sculk sensor: calibrated_sculk_sensor, sculk_sensor
- [ ] target
- [ ] trapped chest: trapped_chest
- [ ] trip wire hook: tripwire_hook

## Effects

- [ ] absorption
- [ ] bad omen
- [ ] blindness
- [ ] breath of the nautilus
- [ ] conduit power
- [ ] darkness
- [ ] dolphins grace
- [ ] fire resistance
- [ ] freezing
- [ ] glowing
- [ ] haste
- [ ] health boost
- [ ] hero of the village
- [ ] hunger *first*
- [ ] infested
- [ ] instant damage
- [ ] instant health
- [ ] invisibility
- [ ] jump boost
- [ ] levitation
- [ ] luck (left out: only by a command)
- [ ] mining fatigue
- [ ] nausea
- [ ] night vision
- [ ] oozing
- [ ] poison *first*
- [ ] raid omen
- [ ] regeneration
- [ ] resistance
- [ ] saturation
- [ ] slow falling
- [ ] slowness
- [ ] speed
- [ ] strength
- [ ] trial omen
- [ ] unluck (left out: only by a command)
- [ ] water breathing
- [ ] weakness
- [ ] weaving
- [ ] wind charged
- [ ] wither

## Kinds of damage

- [ ] arrow *first*
- [ ] bad respawn point
- [ ] cactus *first*
- [ ] campfire
- [ ] cramming
- [ ] dragon breath
- [ ] drown *first*
- [ ] dry out
- [ ] ender pearl
- [ ] explosion *first*
- [ ] fall *first*
- [ ] falling anvil
- [ ] falling block
- [ ] falling stalactite
- [ ] fireball
- [ ] fireworks
- [ ] fly into wall
- [ ] freeze
- [ ] generic (left out: only an operator or creative mode)
- [ ] generic kill (left out: only an operator or creative mode)
- [ ] hot floor
- [ ] in fire *first*
- [ ] in wall *first*
- [ ] indirect magic
- [ ] lava *first*
- [ ] lightning bolt
- [ ] mace smash
- [ ] magic
- [ ] mob attack *first*
- [ ] mob attack no aggro
- [ ] mob projectile *first*
- [ ] on fire *first*
- [ ] out of world
- [ ] outside border
- [ ] player attack
- [ ] player explosion
- [ ] sonic boom
- [ ] spear
- [ ] spit
- [ ] stalagmite
- [ ] starve *first*
- [ ] sting
- [ ] sulfur cube hot
- [ ] sweet berry bush
- [ ] thorns
- [ ] thrown
- [ ] trident
- [ ] unattributed fireball
- [ ] wind charge
- [ ] wither
- [ ] wither skull

## Enchantments

- [ ] aqua affinity
- [ ] bane of arthropods
- [ ] binding curse
- [ ] blast protection
- [ ] breach
- [ ] channeling
- [ ] density
- [ ] depth strider
- [ ] efficiency
- [ ] feather falling
- [ ] fire aspect
- [ ] fire protection
- [ ] flame
- [ ] fortune
- [ ] frost walker
- [ ] impaling
- [ ] infinity
- [ ] knockback
- [ ] looting
- [ ] loyalty
- [ ] luck of the sea
- [ ] lunge
- [ ] lure
- [ ] mending
- [ ] multishot
- [ ] piercing
- [ ] power
- [ ] projectile protection
- [ ] protection
- [ ] punch
- [ ] quick charge
- [ ] respiration
- [ ] riptide
- [ ] sharpness
- [ ] silk touch
- [ ] smite
- [ ] soul speed
- [ ] sweeping edge
- [ ] swift sneak
- [ ] thorns
- [ ] unbreaking
- [ ] vanishing curse
- [ ] wind burst

## What a client can tell the server

- [x] accept teleportation
- [ ] attack *first*
- [ ] block entity tag query (left out: only an operator or creative mode)
- [ ] bundle item selected
- [ ] change difficulty (left out: only an operator or creative mode)
- [ ] change game mode (left out: only an operator or creative mode)
- [x] chat
- [ ] chat ack
- [x] chat command
- [ ] chat command signed (left out: the bot plays in offline mode and signs nothing)
- [ ] chat session update (left out: the bot plays in offline mode and signs nothing)
- [ ] chunk batch received
- [x] client command
- [ ] client information
- [ ] client tick end
- [ ] command suggestion
- [ ] configuration acknowledged
- [ ] container button click
- [x] container click
- [ ] container close *first*
- [ ] container slot state changed
- [ ] cookie response
- [ ] custom click action
- [ ] custom payload
- [ ] debug subscription request (left out: only an operator or creative mode)
- [ ] edit book
- [ ] entity tag query (left out: only an operator or creative mode)
- [ ] interact
- [ ] jigsaw generate (left out: only an operator or creative mode)
- [ ] keep alive
- [ ] lock difficulty (left out: only an operator or creative mode)
- [ ] move player pos
- [x] move player pos rot
- [ ] move player rot
- [ ] move player status only
- [ ] move vehicle
- [ ] paddle boat
- [ ] pick item from block
- [ ] pick item from entity
- [ ] ping request
- [ ] place recipe
- [ ] player abilities
- [x] player action
- [ ] player command *first*
- [x] player input
- [ ] player loaded
- [ ] pong
- [ ] punch
- [ ] recipe book change settings
- [ ] recipe book seen recipe
- [ ] rename item
- [ ] resource pack
- [ ] seen advancements
- [ ] select trade
- [ ] set beacon
- [x] set carried item
- [ ] set command block (left out: only an operator or creative mode)
- [ ] set command minecart (left out: only an operator or creative mode)
- [ ] set creative mode slot (left out: only an operator or creative mode)
- [ ] set game rule (left out: only an operator or creative mode)
- [ ] set jigsaw block (left out: only an operator or creative mode)
- [ ] set structure block (left out: only an operator or creative mode)
- [ ] set test block (left out: only an operator or creative mode)
- [ ] sign update
- [ ] spectator action (left out: only an operator or creative mode)
- [ ] teleport to entity (left out: only an operator or creative mode)
- [ ] test instance block action (left out: only an operator or creative mode)
- [ ] use item *first*
- [x] use item on *first*
