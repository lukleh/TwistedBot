# What is known about the game

How everything in Minecraft 26.4.1 can be had, from empty hands. Made by `go run ./cmd/know -write`; do not edit it here.

This is the game, and not what the bot can do: that stands under Actions. `go run ./cmd/know plan cake` prints the plan for anything, `all` for everything.

| | there is a way | none in survival | missing |
|---|---:|---:|---:|
| block | 1294 | 17 | 0 |
| block, special ones | 20 | 0 | 0 |
| effect | 38 | 3 | 0 |
| enchantment | 43 | 0 | 0 |
| item | 1561 | 125 | 0 |
| item, special ones | 955 | 6 | 0 |
| loot | 66 | 2 | 0 |
| mob | 91 | 4 | 0 |
| mob, special ones | 110 | 0 | 0 |
| other | 11 | 0 | 0 |
| place | 129 | 1 | 0 |

## Not to be had in survival

- it is only there while a piston moves: `block:moving_piston`
- no dimension has this biome: `place:the_void`
- no potion, food or mob gives it: `effect:health_boost`, `effect:luck`, `effect:unluck`
- no recipe makes this potion: `item:lingering_potion{luck}`, `item:potion{luck}`, `item:splash_potion{luck}`, `item:tipped_arrow{luck}`
- no structure has it: `loot:dispensers/trial_chambers/water`
- nobody can pick it up: `item:bedrock`, `item:budding_amethyst`, `item:chorus_plant`, `item:dirt_path`, `item:end_portal_frame`, `item:farmland`, `item:frogspawn`, `item:infested_chiseled_stone_bricks`, `item:infested_cobblestone`, `item:infested_cracked_stone_bricks`, `item:infested_deepslate`, `item:infested_mossy_stone_bricks`, `item:infested_stone`, `item:infested_stone_bricks`, `item:reinforced_deepslate`, `item:spawner`, `item:suspicious_gravel`, `item:suspicious_sand`, `item:trial_spawner`, `item:vault`
- nothing places it: it is from old worlds: `block:petrified_oak_slab`, `item:petrified_oak_slab`
- only a command makes it: `mob:giant`, `mob:illusioner`, `mob:mannequin`
- only from another player, whom a charged creeper kills: `block:player_head`, `block:player_wall_head`, `item:player_head`, `item:player_head{binding_curse}`, `item:player_head{vanishing_curse}`, `mob:player`
- only in a world that was made with a bonus chest: `loot:chests/spawn_bonus_chest`
- only in creative mode: `block:barrier`, `block:chain_command_block`, `block:command_block`, `block:jigsaw`, `block:light`, `block:repeating_command_block`, `block:structure_block`, `block:structure_void`, `block:test_block`, `block:test_instance_block`, `item:allay_spawn_egg`, `item:armadillo_spawn_egg`, `item:axolotl_spawn_egg`, `item:barrier`, `item:bat_spawn_egg`, `item:bee_spawn_egg`, `item:blaze_spawn_egg`, `item:bogged_spawn_egg`, `item:breeze_spawn_egg`, `item:camel_husk_spawn_egg`, `item:camel_spawn_egg`, `item:cat_spawn_egg`, `item:cave_spider_spawn_egg`, `item:chain_command_block`, `item:chicken_spawn_egg`, `item:cod_spawn_egg`, `item:command_block`, `item:command_block_minecart`, `item:copper_golem_spawn_egg`, `item:cow_spawn_egg`, `item:creaking_spawn_egg`, `item:creeper_spawn_egg`, `item:debug_stick`, `item:dolphin_spawn_egg`, `item:donkey_spawn_egg`, `item:drowned_spawn_egg`, `item:elder_guardian_spawn_egg`, `item:ender_dragon_spawn_egg`, `item:enderman_spawn_egg`, `item:endermite_spawn_egg`, `item:evoker_spawn_egg`, `item:fox_spawn_egg`, `item:frog_spawn_egg`, `item:frostbite_spawn_egg`, `item:ghast_spawn_egg`, `item:glow_squid_spawn_egg`, `item:goat_spawn_egg`, `item:guardian_spawn_egg`, `item:happy_ghast_spawn_egg`, `item:hoglin_spawn_egg`, `item:horse_spawn_egg`, `item:husk_spawn_egg`, `item:iron_golem_spawn_egg`, `item:jigsaw`, `item:knowledge_book`, `item:light`, `item:llama_spawn_egg`, `item:magma_cube_spawn_egg`, `item:mooshroom_spawn_egg`, `item:mule_spawn_egg`, `item:nautilus_spawn_egg`, `item:ocelot_spawn_egg`, `item:panda_spawn_egg`, `item:parched_spawn_egg`, `item:parrot_spawn_egg`, `item:phantom_spawn_egg`, `item:pig_spawn_egg`, `item:piglin_brute_spawn_egg`, `item:piglin_spawn_egg`, `item:pillager_spawn_egg`, `item:polar_bear_spawn_egg`, `item:pufferfish_spawn_egg`, `item:rabbit_spawn_egg`, `item:ravager_spawn_egg`, `item:repeating_command_block`, `item:salmon_spawn_egg`, `item:sheep_spawn_egg`, `item:shulker_spawn_egg`, `item:silverfish_spawn_egg`, `item:skeleton_horse_spawn_egg`, `item:skeleton_spawn_egg`, `item:slime_spawn_egg`, `item:sniffer_spawn_egg`, `item:snow_golem_spawn_egg`, `item:spider_spawn_egg`, `item:squid_spawn_egg`, `item:stray_spawn_egg`, `item:strider_spawn_egg`, `item:structure_block`, `item:structure_void`, `item:sulfur_cube_spawn_egg`, `item:tadpole_spawn_egg`, `item:test_block`, `item:test_instance_block`, `item:trader_llama_spawn_egg`, `item:tropical_fish_spawn_egg`, `item:turtle_spawn_egg`, `item:vex_spawn_egg`, `item:villager_spawn_egg`, `item:vindicator_spawn_egg`, `item:wandering_trader_spawn_egg`, `item:warden_spawn_egg`, `item:witch_spawn_egg`, `item:wither_skeleton_spawn_egg`, `item:wither_spawn_egg`, `item:wolf_spawn_egg`, `item:zoglin_spawn_egg`, `item:zombie_horse_spawn_egg`, `item:zombie_nautilus_spawn_egg`, `item:zombie_spawn_egg`, `item:zombie_villager_spawn_egg`, `item:zombified_piglin_spawn_egg`
- that is nothing: `block:air`, `block:cave_air`, `block:void_air`, `item:air`

## Actions

What there is to do in the game, and for how many of the ways with it the bot has code (`internal/skills/abilities.go`).
With all that, from empty hands, the bot can get 474 of the 1561 items that can be had. The other table is what to write next: each
time the action that opens the most items, when all those above it are done for the whole game.

| action | ways | the bot can do |
|---|---:|---:|
| none | 199 | 199 |
| find | 1435 | 43 |
| mine | 72 | 28 |
| dig | 1319 | 38 |
| place | 1223 | 2 |
| craft | 1325 | 1206 |
| cut stone | 382 | 0 |
| smelt | 454 | 85 |
| cook on fire | 9 | 0 |
| brew | 292 | 0 |
| smith | 12 | 0 |
| anvil | 717 | 0 |
| grind | 1 | 0 |
| enchant | 544 | 0 |
| kill | 121 | 22 |
| shear | 20 | 0 |
| use on block | 489 | 0 |
| use on mob | 32 | 0 |
| use item | 2 | 0 |
| throw | 98 | 0 |
| open | 75 | 0 |
| brush | 6 | 0 |
| fish | 2 | 0 |
| barter | 1 | 0 |
| trade | 1271 | 0 |
| hit back | 1 | 0 |
| plant | 27 | 0 |
| breed | 28 | 0 |
| tame | 8 | 0 |
| build mob | 4 | 0 |
| enter portal | 3 | 0 |
| follow eyes | 1 | 0 |
| eat | 56 | 46 |
| drink | 52 | 0 |
| sleep | 1 | 0 |
| lure | 14 | 0 |
| wait | 196 | 0 |

| next action | items that can be had then | more |
|---|---:|---:|
| dig | 481 | 7 |
| find | 977 | 496 |
| open | 1076 | 99 |
| enter portal | 1164 | 88 |
| use on block | 1257 | 93 |
| anvil | 1309 | 52 |
| place | 1351 | 42 |
| kill | 1384 | 33 |
| wait | 1419 | 35 |
| brush | 1447 | 28 |
| follow eyes | 1467 | 20 |
| craft | 1501 | 34 |
| smith | 1513 | 12 |
| lure | 1525 | 12 |
| trade | 1536 | 11 |
| drink | 1542 | 6 |
| use on mob | 1546 | 4 |
| breed | 1551 | 5 |
| build mob | 1554 | 3 |
| use item | 1556 | 2 |
| throw | 1558 | 2 |
| plant | 1560 | 2 |
| hit back | 1561 | 1 |

These open no more items: mine, cut stone, smelt, cook on fire, brew, grind, enchant, shear, fish, barter, tame, eat, sleep.

## Left out

These are no things of their own, only looks or content, so the table above does not count them: patterns of banners,
trims of armour, what is on a map that somebody draws, which sound a goat horn has, stars and flight of fireworks,
pictures of paintings, colours of leather, and the kinds of cats, cows, pigs, wolves and villagers that give nothing else.

These are ways to the same thing in another state, and the plans do not know them: two worn tools that are put together in
the window or in a grindstone, a map that is made wider with paper, a compass that is bound to a lodestone, and how many
layers of snow lie on each other.

## Plans

Ticks are guesses: twenty are a second. Looking for something is the most of it.

### wooden_pickaxe: 1314 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 3 block:oak_log with place:overworld; 940 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
4. dig 3 item:oak_log from 3 block:oak_log, with other:hand; 204 ticks
5. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
6. craft 4 item:stick from 2 item:oak_planks; 20 ticks
7. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
8. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
9. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks

### torch: 1453 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 1 block:coal_ore with place:overworld; 66 ticks; height 0 to 96
4. find 3 block:oak_log with place:overworld; 940 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
5. dig 3 item:oak_log from 3 block:oak_log, with other:hand; 204 ticks
6. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
7. craft 4 item:stick from 2 item:oak_planks; 20 ticks
8. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
9. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
10. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
11. dig 1 item:coal from 1 block:coal_ore, with item:wooden_pickaxe; 53 ticks
12. craft 4 item:torch from 1 item:coal, 1 item:stick; 20 ticks

### furnace: 1662 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 8 block:stone with place:overworld; 40 ticks; height 0 to 96
4. find 3 block:oak_log with place:overworld; 940 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
5. dig 3 item:oak_log from 3 block:oak_log, with other:hand; 204 ticks
6. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
7. craft 4 item:stick from 2 item:oak_planks; 20 ticks
8. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
9. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
10. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
11. dig 8 item:cobblestone from 8 block:stone, with item:wooden_pickaxe; 248 ticks
12. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks

### white_bed: 3959 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 2 block:oak_log with place:overworld; 898 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
4. dig 2 item:oak_log from 2 block:oak_log, with other:hand; 136 ticks
5. craft 8 item:oak_planks from 2 item:oak_log; 40 ticks
6. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
7. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
8. find 4 mob:sheep with place:overworld; 2586 ticks; biome badlands or bamboo_jungle or birch_forest or cherry_grove or 23 others; light 9 to 15; on grass_block
9. is 3 mob:sheep{color=white} from 3.67 mob:sheep
10. kill 3 item:white_wool from 3 mob:sheep{color=white}, with other:hand; 210 ticks
11. craft 1 item:white_bed from 3 item:white_wool, 3 item:oak_planks, with block:crafting_table; 60 ticks

### iron_pickaxe: 2540 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
4. find 3 block:iron_ore with place:overworld; 150 ticks; height 0 to 64
5. find 5 block:oak_log with place:overworld; 1025 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
6. dig 5 item:oak_log from 5 block:oak_log, with other:hand; 340 ticks
7. smelt 600 other:heat from 2 item:oak_log
8. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
9. craft 8 item:stick from 4 item:oak_planks; 40 ticks
10. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
11. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
12. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
13. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
14. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
15. place 1 block:furnace from 1 item:furnace; 10 ticks
16. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
17. dig 3 item:raw_iron from 3 block:iron_ore, with item:stone_pickaxe; 93 ticks
18. smelt 3 item:iron_ingot from 3 item:raw_iron, 600 other:heat, with block:furnace; 6 ticks; wait 600
19. craft 1 item:iron_pickaxe from 3 item:iron_ingot, 2 item:stick, with block:crafting_table; 60 ticks

### bucket: 2520 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
4. find 3 block:iron_ore with place:overworld; 150 ticks; height 0 to 64
5. find 5 block:oak_log with place:overworld; 1025 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
6. dig 5 item:oak_log from 5 block:oak_log, with other:hand; 340 ticks
7. smelt 600 other:heat from 2 item:oak_log
8. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
9. craft 4 item:stick from 2 item:oak_planks; 20 ticks
10. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
11. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
12. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
13. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
14. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
15. place 1 block:furnace from 1 item:furnace; 10 ticks
16. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
17. dig 3 item:raw_iron from 3 block:iron_ore, with item:stone_pickaxe; 93 ticks
18. smelt 3 item:iron_ingot from 3 item:raw_iron, 600 other:heat, with block:furnace; 6 ticks; wait 600
19. craft 1 item:bucket from 3 item:iron_ingot, with block:crafting_table; 60 ticks

### shield: 2274 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
4. find 1 block:iron_ore with place:overworld; 50 ticks; height 0 to 64
5. find 5 block:oak_log with place:overworld; 1025 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
6. dig 5 item:oak_log from 5 block:oak_log, with other:hand; 340 ticks
7. smelt 300 other:heat from 1 item:oak_log
8. craft 16 item:oak_planks from 4 item:oak_log; 80 ticks
9. craft 4 item:stick from 2 item:oak_planks; 20 ticks
10. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
11. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
12. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
13. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
14. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
15. place 1 block:furnace from 1 item:furnace; 10 ticks
16. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
17. dig 1 item:raw_iron from 1 block:iron_ore, with item:stone_pickaxe; 31 ticks
18. smelt 1 item:iron_ingot from 1 item:raw_iron, 200 other:heat, with block:furnace; 2 ticks; wait 200
19. craft 1 item:shield from 6 item:oak_planks, 1 item:iron_ingot, with block:crafting_table; 60 ticks

### bow: 5384 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 2 block:oak_log with place:overworld; 898 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
4. dig 2 item:oak_log from 2 block:oak_log, with other:hand; 136 ticks
5. craft 8 item:oak_planks from 2 item:oak_log; 40 ticks
6. craft 4 item:stick from 2 item:oak_planks; 20 ticks
7. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
8. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
9. wait 1 other:dark with place:overworld; wait 6000
10. find 3 mob:spider with place:overworld, with other:dark; 2011 ticks; light 0 to 7
11. kill 3 item:string from 3 mob:spider, with other:hand; 330 ticks; danger 4
12. craft 1 item:bow from 3 item:stick, 3 item:string, with block:crafting_table; 60 ticks

### arrow: 3210 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. wait 1 other:dark with place:overworld; wait 6000
4. find 1 mob:skeleton with place:overworld, with other:dark; 1100 ticks; light 0 to 7
5. kill 1 item:arrow from 1 mob:skeleton, with other:hand; 130 ticks; danger 6

### bread: 8466 ticks

1. is 1 place:overworld
2. find 1 place:mineshaft with place:overworld; 8231 ticks; danger 1; mobs cave_spider
3. find 2 loot:chests/abandoned_mineshaft with place:mineshaft; 80 ticks
4. open 1 item:bread from 1.09 loot:chests/abandoned_mineshaft; 65 ticks

### cooked_beef: 3766 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 8 block:stone with place:overworld; 40 ticks; height 0 to 96
4. find 4 block:oak_log with place:overworld; 982 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
5. dig 4 item:oak_log from 4 block:oak_log, with other:hand; 272 ticks
6. smelt 300 other:heat from 1 item:oak_log
7. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
8. craft 4 item:stick from 2 item:oak_planks; 20 ticks
9. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
10. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
11. find 1 mob:cow with place:overworld; 1851 ticks; biome badlands or bamboo_jungle or birch_forest or dappled_forest or 21 others; light 9 to 15; on grass_block
12. kill 2 item:beef from 1 mob:cow, with other:hand; 80 ticks
13. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
14. dig 8 item:cobblestone from 8 block:stone, with item:wooden_pickaxe; 248 ticks
15. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
16. place 1 block:furnace from 1 item:furnace; 10 ticks
17. smelt 1 item:cooked_beef from 1 item:beef, 200 other:heat, with block:furnace; 2 ticks; wait 200

### diamond_pickaxe: 3691 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
4. find 3 block:iron_ore with place:overworld; 150 ticks; height 0 to 64
5. find 3 block:deepslate_diamond_ore with place:overworld; 956 ticks; danger 1; height -64 to 0
6. find 5 block:oak_log with place:overworld; 1025 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
7. dig 5 item:oak_log from 5 block:oak_log, with other:hand; 340 ticks
8. smelt 600 other:heat from 2 item:oak_log
9. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
10. craft 8 item:stick from 4 item:oak_planks; 40 ticks
11. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
12. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
13. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
14. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
15. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
16. place 1 block:furnace from 1 item:furnace; 10 ticks
17. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
18. dig 3 item:raw_iron from 3 block:iron_ore, with item:stone_pickaxe; 93 ticks
19. smelt 3 item:iron_ingot from 3 item:raw_iron, 600 other:heat, with block:furnace; 6 ticks; wait 600
20. craft 1 item:iron_pickaxe from 3 item:iron_ingot, 2 item:stick, with block:crafting_table; 60 ticks
21. dig 3 item:diamond from 3 block:deepslate_diamond_ore, with item:iron_pickaxe; 93 ticks
22. craft 1 item:diamond_pickaxe from 3 item:diamond, 2 item:stick, with block:crafting_table; 60 ticks

### enchanting_table: 9149 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 1 block:water with place:overworld; 5 ticks; height 0 to 64
4. find 4 block:lava with place:overworld; 34 ticks; height -64 to 0
5. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
6. find 6 block:iron_ore with place:overworld; 300 ticks; height 0 to 64
7. find 5 block:deepslate_diamond_ore with place:overworld; 1594 ticks; danger 1; height -64 to 0
8. find 3 block:sugar_cane with place:overworld; 881 ticks
9. dig 3 item:sugar_cane from 3 block:sugar_cane, with other:hand; 24 ticks
10. find 7 block:oak_log with place:overworld; 1110 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
11. dig 7 item:oak_log from 7 block:oak_log, with other:hand; 476 ticks
12. smelt 1200 other:heat from 4 item:oak_log
13. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
14. craft 8 item:stick from 4 item:oak_planks; 40 ticks
15. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
16. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
17. craft 3 item:paper from 3 item:sugar_cane, with block:crafting_table; 60 ticks
18. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
19. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
20. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
21. place 1 block:furnace from 1 item:furnace; 10 ticks
22. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
23. dig 6 item:raw_iron from 6 block:iron_ore, with item:stone_pickaxe; 186 ticks
24. smelt 6 item:iron_ingot from 6 item:raw_iron, 1200 other:heat, with block:furnace; 12 ticks; wait 1200
25. craft 1 item:bucket from 3 item:iron_ingot, with block:crafting_table; 60 ticks
26. use on block 1 item:water_bucket from 1 item:bucket, 1 block:water; 10 ticks
27. use on block 4 block:obsidian from 4 block:lava, with item:water_bucket; 240 ticks
28. find 1 mob:cow with place:overworld; 1851 ticks; biome badlands or bamboo_jungle or birch_forest or dappled_forest or 21 others; light 9 to 15; on grass_block
29. kill 1 item:leather from 1 mob:cow, with other:hand; 80 ticks
30. craft 1 item:iron_pickaxe from 3 item:iron_ingot, 2 item:stick, with block:crafting_table; 60 ticks
31. dig 5 item:diamond from 5 block:deepslate_diamond_ore, with item:iron_pickaxe; 155 ticks
32. craft 1 item:diamond_pickaxe from 3 item:diamond, 2 item:stick, with block:crafting_table; 60 ticks
33. craft 1 item:book from 3 item:paper, 1 item:leather; 20 ticks
34. dig 4 item:obsidian from 4 block:obsidian, with item:diamond_pickaxe; 784 ticks
35. craft 1 item:enchanting_table from 1 item:book, 2 item:diamond, 4 item:obsidian, with block:crafting_table; 60 ticks

### brewing_stand: 26152 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 1 block:water with place:overworld; 5 ticks; height 0 to 64
4. find 10 block:lava with place:overworld; 86 ticks; height -64 to 0
5. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
6. find 7 block:iron_ore with place:overworld; 350 ticks; height 0 to 64
7. find 10 block:gravel with place:overworld; 57 ticks; height -64 to 80
8. find 8 block:oak_log with place:overworld; 1152 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
9. dig 1 item:flint from 10 block:gravel, with other:hand; 260 ticks
10. dig 8 item:oak_log from 8 block:oak_log, with other:hand; 544 ticks
11. smelt 1500 other:heat from 5 item:oak_log
12. find 3 block:deepslate_diamond_ore with place:overworld; 956 ticks; danger 1; height -64 to 0
13. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
14. craft 8 item:stick from 4 item:oak_planks; 40 ticks
15. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
16. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
17. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
18. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
19. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
20. dig 7 item:raw_iron from 7 block:iron_ore, with item:stone_pickaxe; 217 ticks
21. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
22. place 1 block:furnace from 1 item:furnace; 10 ticks
23. smelt 7 item:iron_ingot from 7 item:raw_iron, 1400 other:heat, with block:furnace; 14 ticks; wait 1400
24. craft 1 item:flint_and_steel from 1 item:iron_ingot, 1 item:flint; 20 ticks
25. craft 1 item:bucket from 3 item:iron_ingot, with block:crafting_table; 60 ticks
26. use on block 1 item:water_bucket from 1 item:bucket, 1 block:water; 10 ticks
27. craft 1 item:iron_pickaxe from 3 item:iron_ingot, 2 item:stick, with block:crafting_table; 60 ticks
28. use on block 10 block:obsidian from 10 block:lava, with item:water_bucket; 600 ticks
29. dig 3 item:diamond from 3 block:deepslate_diamond_ore, with item:iron_pickaxe; 93 ticks
30. craft 1 item:diamond_pickaxe from 3 item:diamond, 2 item:stick, with block:crafting_table; 60 ticks
31. dig 10 item:obsidian from 10 block:obsidian, with item:diamond_pickaxe; 1960 ticks
32. enter portal 1 place:the_nether from 10 item:obsidian, with place:overworld, with item:flint_and_steel; 2000 ticks
33. find 3 block:blackstone with place:the_nether; 15 ticks; height 0 to 128
34. dig 3 item:blackstone from 3 block:blackstone, with item:diamond_pickaxe; 42 ticks
35. find 1 place:fortress with place:the_nether; 11940 ticks; danger 21; mobs blaze or magma_cube or skeleton or wither_skeleton or zombified_piglin
36. find 2 mob:blaze with place:fortress; 600 ticks
37. kill 1 item:blaze_rod from 2 mob:blaze, with other:hand; 260 ticks; danger 24
38. craft 1 item:brewing_stand from 1 item:blaze_rod, 3 item:blackstone, with block:crafting_table; 60 ticks

### blaze_rod: 26034 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
4. find 1 block:water with place:overworld; 5 ticks; height 0 to 64
5. find 10 block:lava with place:overworld; 86 ticks; height -64 to 0
6. find 7 block:iron_ore with place:overworld; 350 ticks; height 0 to 64
7. find 10 block:gravel with place:overworld; 57 ticks; height -64 to 80
8. dig 1 item:flint from 10 block:gravel, with other:hand; 260 ticks
9. find 3 block:deepslate_diamond_ore with place:overworld; 956 ticks; danger 1; height -64 to 0
10. find 8 block:oak_log with place:overworld; 1152 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
11. dig 8 item:oak_log from 8 block:oak_log, with other:hand; 544 ticks
12. smelt 1500 other:heat from 5 item:oak_log
13. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
14. craft 8 item:stick from 4 item:oak_planks; 40 ticks
15. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
16. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
17. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
18. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
19. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
20. place 1 block:furnace from 1 item:furnace; 10 ticks
21. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
22. dig 7 item:raw_iron from 7 block:iron_ore, with item:stone_pickaxe; 217 ticks
23. smelt 7 item:iron_ingot from 7 item:raw_iron, 1400 other:heat, with block:furnace; 14 ticks; wait 1400
24. craft 1 item:bucket from 3 item:iron_ingot, with block:crafting_table; 60 ticks
25. craft 1 item:flint_and_steel from 1 item:iron_ingot, 1 item:flint; 20 ticks
26. craft 1 item:iron_pickaxe from 3 item:iron_ingot, 2 item:stick, with block:crafting_table; 60 ticks
27. dig 3 item:diamond from 3 block:deepslate_diamond_ore, with item:iron_pickaxe; 93 ticks
28. craft 1 item:diamond_pickaxe from 3 item:diamond, 2 item:stick, with block:crafting_table; 60 ticks
29. use on block 1 item:water_bucket from 1 item:bucket, 1 block:water; 10 ticks
30. use on block 10 block:obsidian from 10 block:lava, with item:water_bucket; 600 ticks
31. dig 10 item:obsidian from 10 block:obsidian, with item:diamond_pickaxe; 1960 ticks
32. enter portal 1 place:the_nether from 10 item:obsidian, with place:overworld, with item:flint_and_steel; 2000 ticks
33. find 1 place:fortress with place:the_nether; 11940 ticks; danger 21; mobs blaze or magma_cube or skeleton or wither_skeleton or zombified_piglin
34. find 2 mob:blaze with place:fortress; 600 ticks
35. kill 1 item:blaze_rod from 2 mob:blaze, with other:hand; 260 ticks; danger 24

### ender_pearl: 6893 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. wait 1 other:dark with place:overworld; wait 6000
4. find 2 mob:enderman with place:overworld, with other:dark; 3253 ticks; light 0 to 7
5. kill 1 item:ender_pearl from 2 mob:enderman, with other:hand; 460 ticks; danger 21

### ender_eye: 29082 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
4. find 1 block:water with place:overworld; 5 ticks; height 0 to 64
5. find 10 block:lava with place:overworld; 86 ticks; height -64 to 0
6. find 7 block:iron_ore with place:overworld; 350 ticks; height 0 to 64
7. find 10 block:gravel with place:overworld; 57 ticks; height -64 to 80
8. dig 1 item:flint from 10 block:gravel, with other:hand; 260 ticks
9. find 3 block:deepslate_diamond_ore with place:overworld; 956 ticks; danger 1; height -64 to 0
10. find 8 block:oak_log with place:overworld; 1152 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
11. dig 8 item:oak_log from 8 block:oak_log, with other:hand; 544 ticks
12. smelt 1500 other:heat from 5 item:oak_log
13. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
14. craft 8 item:stick from 4 item:oak_planks; 40 ticks
15. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
16. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
17. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
18. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
19. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
20. place 1 block:furnace from 1 item:furnace; 10 ticks
21. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
22. dig 7 item:raw_iron from 7 block:iron_ore, with item:stone_pickaxe; 217 ticks
23. smelt 7 item:iron_ingot from 7 item:raw_iron, 1400 other:heat, with block:furnace; 14 ticks; wait 1400
24. craft 1 item:bucket from 3 item:iron_ingot, with block:crafting_table; 60 ticks
25. craft 1 item:flint_and_steel from 1 item:iron_ingot, 1 item:flint; 20 ticks
26. craft 1 item:iron_pickaxe from 3 item:iron_ingot, 2 item:stick, with block:crafting_table; 60 ticks
27. dig 3 item:diamond from 3 block:deepslate_diamond_ore, with item:iron_pickaxe; 93 ticks
28. craft 1 item:diamond_pickaxe from 3 item:diamond, 2 item:stick, with block:crafting_table; 60 ticks
29. use on block 1 item:water_bucket from 1 item:bucket, 1 block:water; 10 ticks
30. use on block 10 block:obsidian from 10 block:lava, with item:water_bucket; 600 ticks
31. dig 10 item:obsidian from 10 block:obsidian, with item:diamond_pickaxe; 1960 ticks
32. enter portal 1 place:the_nether from 10 item:obsidian, with place:overworld, with item:flint_and_steel; 2000 ticks
33. find 2 mob:enderman with place:the_nether; 848 ticks; biome nether_wastes or soul_sand_valley or warped_forest
34. kill 1 item:ender_pearl from 2 mob:enderman, with other:hand; 460 ticks; danger 21
35. find 1 place:fortress with place:the_nether; 11940 ticks; danger 21; mobs blaze or magma_cube or skeleton or wither_skeleton or zombified_piglin
36. find 2 mob:blaze with place:fortress; 600 ticks
37. kill 1 item:blaze_rod from 2 mob:blaze, with other:hand; 260 ticks; danger 24
38. craft 2 item:blaze_powder from 1 item:blaze_rod; 20 ticks
39. craft 1 item:ender_eye from 1 item:ender_pearl, 1 item:blaze_powder; 20 ticks

### end_crystal: 34303 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 1 block:water with place:overworld; 5 ticks; height 0 to 64
4. find 10 block:lava with place:overworld; 86 ticks; height -64 to 0
5. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
6. find 7 block:sand with place:overworld; 42 ticks; height 32 to 80
7. find 7 block:iron_ore with place:overworld; 350 ticks; height 0 to 64
8. find 10 block:gravel with place:overworld; 57 ticks; height -64 to 80
9. dig 7 item:sand from 7 block:sand, with other:hand; 161 ticks
10. dig 1 item:flint from 10 block:gravel, with other:hand; 260 ticks
11. find 3 block:deepslate_diamond_ore with place:overworld; 956 ticks; danger 1; height -64 to 0
12. find 14 block:oak_log with place:overworld; 1406 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
13. dig 14 item:oak_log from 14 block:oak_log, with other:hand; 952 ticks
14. smelt 3000 other:heat from 10 item:oak_log
15. craft 16 item:oak_planks from 4 item:oak_log; 80 ticks
16. craft 12 item:stick from 6 item:oak_planks; 60 ticks
17. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
18. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
19. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
20. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
21. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
22. place 1 block:furnace from 1 item:furnace; 10 ticks
23. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
24. dig 7 item:raw_iron from 7 block:iron_ore, with item:stone_pickaxe; 217 ticks
25. smelt 7 item:iron_ingot from 7 item:raw_iron, 1400 other:heat, with block:furnace; 14 ticks; wait 1400
26. craft 1 item:flint_and_steel from 1 item:iron_ingot, 1 item:flint; 20 ticks
27. craft 1 item:wooden_sword from 2 item:oak_planks, 1 item:stick, with block:crafting_table; 60 ticks
28. craft 1 item:bucket from 3 item:iron_ingot, with block:crafting_table; 60 ticks
29. use on block 1 item:water_bucket from 1 item:bucket, 1 block:water; 10 ticks
30. craft 1 item:iron_pickaxe from 3 item:iron_ingot, 2 item:stick, with block:crafting_table; 60 ticks
31. smelt 7 item:glass from 7 item:sand, 1400 other:heat, with block:furnace; 14 ticks; wait 1400
32. use on block 10 block:obsidian from 10 block:lava, with item:water_bucket; 600 ticks
33. dig 3 item:diamond from 3 block:deepslate_diamond_ore, with item:iron_pickaxe; 93 ticks
34. craft 1 item:diamond_pickaxe from 3 item:diamond, 2 item:stick, with block:crafting_table; 60 ticks
35. dig 10 item:obsidian from 10 block:obsidian, with item:diamond_pickaxe; 1960 ticks
36. enter portal 1 place:the_nether from 10 item:obsidian, with place:overworld, with item:flint_and_steel; 2000 ticks
37. find 2 mob:enderman with place:the_nether; 848 ticks; biome nether_wastes or soul_sand_valley or warped_forest
38. kill 1 item:ender_pearl from 2 mob:enderman, with item:wooden_sword; 310 ticks; danger 21
39. find 2 mob:ghast with place:the_nether; 2525 ticks; danger 1; biome basalt_deltas or nether_wastes or soul_sand_valley
40. kill 1 item:ghast_tear from 2 mob:ghast, with item:wooden_sword; 135 ticks; danger 16
41. find 1 place:fortress with place:the_nether; 11940 ticks; danger 21; mobs blaze or magma_cube or skeleton or wither_skeleton or zombified_piglin
42. find 2 mob:blaze with place:fortress; 600 ticks
43. kill 1 item:blaze_rod from 2 mob:blaze, with item:wooden_sword; 185 ticks; danger 24
44. craft 2 item:blaze_powder from 1 item:blaze_rod; 20 ticks
45. craft 1 item:ender_eye from 1 item:ender_pearl, 1 item:blaze_powder; 20 ticks
46. craft 1 item:end_crystal from 7 item:glass, 1 item:ender_eye, 1 item:ghast_tear, with block:crafting_table; 60 ticks

### netherite_pickaxe: 39864 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 1 block:water with place:overworld; 5 ticks; height 0 to 64
4. find 10 block:lava with place:overworld; 86 ticks; height -64 to 0
5. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
6. find 10 block:gravel with place:overworld; 57 ticks; height -64 to 80
7. find 9 block:iron_ore with place:overworld; 450 ticks; height 0 to 64
8. dig 1 item:flint from 10 block:gravel, with other:hand; 260 ticks
9. find 6 block:deepslate_diamond_ore with place:overworld; 1912 ticks; danger 1; height -64 to 0
10. find 11 block:oak_log with place:overworld; 1279 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
11. dig 11 item:oak_log from 11 block:oak_log, with other:hand; 748 ticks
12. smelt 1800 other:heat from 6 item:oak_log
13. craft 20 item:oak_planks from 5 item:oak_log; 100 ticks
14. craft 12 item:stick from 6 item:oak_planks; 60 ticks
15. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
16. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
17. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
18. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
19. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
20. place 1 block:furnace from 1 item:furnace; 10 ticks
21. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
22. dig 9 item:raw_iron from 9 block:iron_ore, with item:stone_pickaxe; 279 ticks
23. smelt 9 item:iron_ingot from 9 item:raw_iron, 1800 other:heat, with block:furnace; 18 ticks; wait 1800
24. craft 1 item:bucket from 3 item:iron_ingot, with block:crafting_table; 60 ticks
25. craft 1 item:flint_and_steel from 1 item:iron_ingot, 1 item:flint; 20 ticks
26. use on block 1 item:water_bucket from 1 item:bucket, 1 block:water; 10 ticks
27. use on block 10 block:obsidian from 10 block:lava, with item:water_bucket; 600 ticks
28. craft 1 item:smithing_table from 2 item:iron_ingot, 4 item:oak_planks, with block:crafting_table; 60 ticks
29. place 1 block:smithing_table from 1 item:smithing_table; 10 ticks
30. craft 1 item:iron_pickaxe from 3 item:iron_ingot, 2 item:stick, with block:crafting_table; 60 ticks
31. dig 6 item:diamond from 6 block:deepslate_diamond_ore, with item:iron_pickaxe; 186 ticks
32. craft 2 item:diamond_pickaxe from 6 item:diamond, 4 item:stick, with block:crafting_table; 120 ticks
33. dig 10 item:obsidian from 10 block:obsidian, with item:diamond_pickaxe; 1960 ticks
34. enter portal 1 place:the_nether from 10 item:obsidian, with place:overworld, with item:flint_and_steel; 2000 ticks
35. find 2 place:bastion_remnant with place:the_nether; 23560 ticks; danger 55; height 33; mobs hoglin or magma_cube or piglin or piglin_brute
36. find 4 loot:chests/bastion_treasure with 2 place:bastion_remnant; 160 ticks
37. open 1 item:netherite_ingot from 2.49 loot:chests/bastion_treasure; 149 ticks
38. open 1 item:netherite_upgrade_smithing_template from 1 loot:chests/bastion_treasure; 60 ticks
39. smith 1 item:netherite_pickaxe from 1 item:diamond_pickaxe, 1 item:netherite_ingot, 1 item:netherite_upgrade_smithing_template, with block:smithing_table; 60 ticks

### elytra: 104602 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 1 block:water with place:overworld; 5 ticks; height 0 to 64
4. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
5. find 10 block:gravel with place:overworld; 57 ticks; height -64 to 80
6. find 10 block:lava with place:overworld; 86 ticks; height -64 to 0
7. dig 1 item:flint from 10 block:gravel, with other:hand; 260 ticks
8. find 7 block:iron_ore with place:overworld; 350 ticks; height 0 to 64
9. find 5 block:deepslate_diamond_ore with place:overworld; 1594 ticks; danger 1; height -64 to 0
10. find 9 block:oak_log with place:overworld; 1194 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
11. dig 9 item:oak_log from 9 block:oak_log, with other:hand; 612 ticks
12. smelt 1500 other:heat from 5 item:oak_log
13. craft 16 item:oak_planks from 4 item:oak_log; 80 ticks
14. craft 12 item:stick from 6 item:oak_planks; 60 ticks
15. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
16. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
17. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
18. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
19. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
20. place 1 block:furnace from 1 item:furnace; 10 ticks
21. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
22. dig 7 item:raw_iron from 7 block:iron_ore, with item:stone_pickaxe; 217 ticks
23. smelt 7 item:iron_ingot from 7 item:raw_iron, 1400 other:heat, with block:furnace; 14 ticks; wait 1400
24. craft 1 item:bucket from 3 item:iron_ingot, with block:crafting_table; 60 ticks
25. craft 1 item:flint_and_steel from 1 item:iron_ingot, 1 item:flint; 20 ticks
26. craft 1 item:iron_pickaxe from 3 item:iron_ingot, 2 item:stick, with block:crafting_table; 60 ticks
27. dig 5 item:diamond from 5 block:deepslate_diamond_ore, with item:iron_pickaxe; 155 ticks
28. craft 1 item:diamond_pickaxe from 3 item:diamond, 2 item:stick, with block:crafting_table; 60 ticks
29. craft 1 item:diamond_sword from 2 item:diamond, 1 item:stick, with block:crafting_table; 60 ticks
30. use on block 1 item:water_bucket from 1 item:bucket, 1 block:water; 10 ticks
31. use on block 10 block:obsidian from 10 block:lava, with item:water_bucket; 600 ticks
32. dig 10 item:obsidian from 10 block:obsidian, with item:diamond_pickaxe; 1960 ticks
33. enter portal 1 place:the_nether from 10 item:obsidian, with place:overworld, with item:flint_and_steel; 2000 ticks
34. find 28 mob:enderman with place:the_nether; 6048 ticks; danger 4; biome nether_wastes or soul_sand_valley or warped_forest
35. find 1 place:fortress with place:the_nether; 11940 ticks; danger 21; mobs blaze or magma_cube or skeleton or wither_skeleton or zombified_piglin
36. find 14 mob:blaze with place:fortress; 4200 ticks
37. kill 7 item:blaze_rod from 14 mob:blaze, with item:diamond_sword; 945 ticks; danger 168
38. craft 14 item:blaze_powder from 7 item:blaze_rod; 140 ticks
39. kill 14 item:ender_pearl from 28 mob:enderman, with item:diamond_sword; 2940 ticks; danger 294
40. craft 13 item:ender_eye from 13 item:ender_pearl, 13 item:blaze_powder; 260 ticks
41. follow eyes 1 place:stronghold with place:overworld, 2 item:ender_eye; 10440 ticks; mobs silverfish
42. enter portal 1 place:the_end from 10.8 item:ender_eye, with place:stronghold; 2000 ticks
43. find 1 mob:ender_dragon with place:the_end; 500 ticks
44. enter portal 1 place:outer_end from 1 item:ender_pearl, 1 mob:ender_dragon, with item:diamond_sword; 2392 ticks; danger 60
45. find 1 place:end_city with place:outer_end; 7607 ticks; danger 10; mobs shulker
46. open 1 item:elytra with place:end_city; 60 ticks

### trident: 214189 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 1 block:copper_ore with place:overworld; 29 ticks; height 0 to 80
4. find 12 block:stone with place:overworld; 60 ticks; height 0 to 96
5. find 3 block:sugar_cane with place:overworld; 881 ticks
6. dig 3 item:sugar_cane from 3 block:sugar_cane, with other:hand; 24 ticks
7. find 54 block:sand with place:overworld; 327 ticks; height 32 to 80
8. find 5 block:birch_log with place:overworld; 3112 ticks; biome birch_forest or dark_forest or flower_forest or forest or 2 others
9. find 4 block:deepslate_redstone_ore with place:overworld; 412 ticks; height -64 to 0
10. dig 5 item:birch_log from 5 block:birch_log, with other:hand; 340 ticks
11. craft 20 item:birch_planks from 5 item:birch_log; 100 ticks
12. craft 12 item:stick from 6 item:birch_planks; 60 ticks
13. craft 1 item:crafting_table from 4 item:birch_planks; 20 ticks
14. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
15. craft 3 item:paper from 3 item:sugar_cane, with block:crafting_table; 60 ticks
16. craft 1 item:cartography_table from 2 item:paper, 4 item:birch_planks, with block:crafting_table; 60 ticks
17. craft 1 item:wooden_pickaxe from 3 item:birch_planks, 2 item:stick, with block:crafting_table; 60 ticks
18. dig 12 item:cobblestone from 12 block:stone, with item:wooden_pickaxe; 372 ticks
19. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
20. place 1 block:furnace from 1 item:furnace; 10 ticks
21. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
22. dig 3.5 item:raw_copper from 1 block:copper_ore, with item:stone_pickaxe; 31 ticks
23. craft 1 item:stone_shovel from 1 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
24. place 1 block:cartography_table from 1 item:cartography_table; 10 ticks
25. find 3 block:deepslate_diamond_ore with place:overworld; 956 ticks; danger 1; height -64 to 0
26. find 16 block:coal_ore with place:overworld; 1058 ticks; height 0 to 96
27. dig 54 item:sand from 54 block:sand, with item:stone_shovel; 648 ticks
28. dig 16 item:coal from 16 block:coal_ore, with item:stone_pickaxe; 496 ticks
29. smelt 2.56e+04 other:heat from 16 item:coal
30. smelt 3 item:copper_ingot from 3 item:raw_copper, 600 other:heat, with block:furnace; 6 ticks; wait 600
31. craft 1 item:copper_pickaxe from 3 item:copper_ingot, 2 item:stick, with block:crafting_table; 60 ticks
32. find 71 block:iron_ore with place:overworld; 3550 ticks; height 0 to 64
33. smelt 54 item:glass from 54 item:sand, 1.08e+04 other:heat, with block:furnace; 108 ticks; wait 10800
34. craft 144 item:glass_pane from 54 item:glass, with block:crafting_table; 540 ticks
35. dig 71 item:raw_iron from 71 block:iron_ore, with item:copper_pickaxe; 1846 ticks
36. smelt 71 item:iron_ingot from 71 item:raw_iron, 1.42e+04 other:heat, with block:furnace; 142 ticks; wait 14200
37. craft 1 item:iron_pickaxe from 3 item:iron_ingot, 2 item:stick, with block:crafting_table; 60 ticks
38. dig 3 item:diamond from 3 block:deepslate_diamond_ore, with item:iron_pickaxe; 93 ticks
39. dig 18 item:redstone from 4 block:deepslate_redstone_ore, with item:iron_pickaxe; 124 ticks
40. craft 1 item:diamond_pickaxe from 3 item:diamond, 2 item:stick, with block:crafting_table; 60 ticks
41. craft 17 item:compass from 68 item:iron_ingot, 17 item:redstone, with block:crafting_table; 1020 ticks
42. find 344 block:emerald_ore with place:overworld; 32663 ticks; biome cherry_grove or frozen_peaks or grove or jagged_peaks or 6 others; height 0 to 128
43. dig 344 item:emerald from 344 block:emerald_ore, with item:diamond_pickaxe; 6880 ticks
44. find 1 place:villages with place:overworld; 38670 ticks; danger 3; one of village_desert or village_plains or village_savanna or village_snowy or village_taiga
45. find 2 mob:villager with place:villages; 400 ticks
46. wait 2 mob:villager{cartographer} from 2 mob:villager, with block:cartography_table; 20 ticks; wait 1200
47. trade 2 mob:villager{cartographer,level=2} from 140 item:emerald, 2 mob:villager{cartographer}; 800 ticks
48. trade 2 mob:villager{cartographer,level=3} from 132 item:glass_pane, 2 mob:villager{cartographer,level=2}; 1680 ticks
49. trade 17 item:buried_trial_chambers_map from 204 item:emerald, 17 item:compass, with 1.5 mob:villager{cartographer,level=3}; 880 ticks; wait 8500
50. find 17 place:trial_chambers from 17 item:buried_trial_chambers_map, with place:overworld; 85000 ticks; danger 204; height -40 to -20; mobs bogged or breeze or cave_spider or husk or 6 others
51. find 49 loot:chests/trial_chambers/reward with 17 place:trial_chambers; 1960 ticks
52. open 1 item:trident from 48.01 loot:chests/trial_chambers/reward; 2880 ticks

### totem_of_undying: 63667 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. wait 1 mob:pillager{captain}; wait 63000
4. kill 1 item:ominous_bottle from 1 mob:pillager{captain}, with other:hand; 150 ticks; danger 8
5. drink 1 effect:bad_omen from 1 item:ominous_bottle; 32 ticks
6. find 1 place:villages with place:overworld; 38670 ticks; danger 3; one of village_desert or village_plains or village_savanna or village_snowy or village_taiga
7. wait 1 other:raid from 1 effect:bad_omen, with place:villages; wait 600
8. wait 1 mob:evoker with other:raid; wait 6000; danger 60
9. kill 1 item:totem_of_undying from 1 mob:evoker, with other:hand; 150 ticks; danger 20

### beacon: 93402 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 1 block:water with place:overworld; 5 ticks; height 0 to 64
4. find 5 block:sand with place:overworld; 30 ticks; height 32 to 80
5. find 10 block:gravel with place:overworld; 57 ticks; height -64 to 80
6. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
7. find 13 block:lava with place:overworld; 112 ticks; height -64 to 0
8. dig 5 item:sand from 5 block:sand, with other:hand; 115 ticks
9. dig 1 item:flint from 10 block:gravel, with other:hand; 260 ticks
10. find 7 block:iron_ore with place:overworld; 350 ticks; height 0 to 64
11. find 5 block:deepslate_diamond_ore with place:overworld; 1594 ticks; danger 1; height -64 to 0
12. find 12 block:oak_log with place:overworld; 1322 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
13. dig 12 item:oak_log from 12 block:oak_log, with other:hand; 816 ticks
14. smelt 2400 other:heat from 8 item:oak_log
15. craft 16 item:oak_planks from 4 item:oak_log; 80 ticks
16. craft 12 item:stick from 6 item:oak_planks; 60 ticks
17. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
18. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
19. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
20. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
21. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
22. place 1 block:furnace from 1 item:furnace; 10 ticks
23. smelt 5 item:glass from 5 item:sand, 1000 other:heat, with block:furnace; 10 ticks; wait 1000
24. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
25. dig 7 item:raw_iron from 7 block:iron_ore, with item:stone_pickaxe; 217 ticks
26. smelt 7 item:iron_ingot from 7 item:raw_iron, 1400 other:heat, with block:furnace; 14 ticks; wait 1400
27. craft 1 item:bucket from 3 item:iron_ingot, with block:crafting_table; 60 ticks
28. craft 1 item:flint_and_steel from 1 item:iron_ingot, 1 item:flint; 20 ticks
29. use on block 1 item:water_bucket from 1 item:bucket, 1 block:water; 10 ticks
30. use on block 13 block:obsidian from 13 block:lava, with item:water_bucket; 780 ticks
31. craft 1 item:iron_pickaxe from 3 item:iron_ingot, 2 item:stick, with block:crafting_table; 60 ticks
32. dig 5 item:diamond from 5 block:deepslate_diamond_ore, with item:iron_pickaxe; 155 ticks
33. craft 1 item:diamond_pickaxe from 3 item:diamond, 2 item:stick, with block:crafting_table; 60 ticks
34. craft 1 item:diamond_sword from 2 item:diamond, 1 item:stick, with block:crafting_table; 60 ticks
35. dig 13 item:obsidian from 13 block:obsidian, with item:diamond_pickaxe; 2548 ticks
36. enter portal 1 place:the_nether from 10 item:obsidian, with place:overworld, with item:flint_and_steel; 2000 ticks
37. find 4 block:soul_sand with place:the_nether; 445 ticks; biome nether_wastes or soul_sand_valley; height 16 to 112
38. find 1 place:fortress with place:the_nether; 11940 ticks; danger 21; mobs blaze or magma_cube or skeleton or wither_skeleton or zombified_piglin
39. find 120 mob:wither_skeleton with place:fortress; 36000 ticks
40. kill 3 item:wither_skeleton_skull from 120 mob:wither_skeleton, with item:diamond_sword; 8100 ticks; danger 180
41. build mob 1 mob:wither from 4 block:soul_sand, 3 item:wither_skeleton_skull; 80 ticks
42. kill 1 item:nether_star from 1 mob:wither, with item:diamond_sword; 592 ticks; danger 100
43. craft 1 item:beacon from 5 item:glass, 1 item:nether_star, 3 item:obsidian, with block:crafting_table; 60 ticks

### conduit: 74518 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 4 block:stone with place:overworld; 20 ticks; height 0 to 96
4. find 3 block:oak_log with place:overworld; 940 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
5. dig 3 item:oak_log from 3 block:oak_log, with other:hand; 204 ticks
6. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
7. craft 4 item:stick from 2 item:oak_planks; 20 ticks
8. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
9. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
10. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
11. dig 4 item:cobblestone from 4 block:stone, with item:wooden_pickaxe; 124 ticks
12. craft 2 item:stone_sword from 4 item:cobblestone, 2 item:stick, with block:crafting_table; 120 ticks
13. find 1 place:shipwrecks with place:overworld; 14230 ticks; one of shipwreck or shipwreck_beached
14. find 1 loot:chests/shipwreck_map with place:shipwrecks; 40 ticks
15. open 1 item:buried_treasure_map from 1 loot:chests/shipwreck_map; 60 ticks
16. find 1 place:buried_treasure from 1 item:buried_treasure_map, with place:overworld; 5000 ticks
17. find 1 loot:chests/buried_treasure with place:buried_treasure; 40 ticks
18. open 1 item:heart_of_the_sea from 1 loot:chests/buried_treasure; 60 ticks
19. find 160 mob:nautilus with place:overworld; 42650 ticks; biome cold_ocean or deep_cold_ocean or deep_frozen_ocean or deep_lukewarm_ocean or 5 others; height 38 to 58; under water
20. kill 8 item:nautilus_shell from 160 mob:nautilus, with 2 item:stone_sword; 10800 ticks
21. craft 1 item:conduit from 8 item:nautilus_shell, 1 item:heart_of_the_sea, with block:crafting_table; 60 ticks

### golden_apple: 17015 ticks

1. is 1 place:overworld
2. find 2 place:mineshaft with place:overworld; 16462 ticks; danger 2; mobs cave_spider
3. find 4 loot:chests/abandoned_mineshaft with 2 place:mineshaft; 160 ticks
4. open 1 item:golden_apple from 3.55 loot:chests/abandoned_mineshaft; 213 ticks

### bookshelf: 5864 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 9 block:sugar_cane with place:overworld; 1273 ticks
4. dig 9 item:sugar_cane from 9 block:sugar_cane, with other:hand; 72 ticks
5. find 3 block:oak_log with place:overworld; 940 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
6. dig 3 item:oak_log from 3 block:oak_log, with other:hand; 204 ticks
7. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
8. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
9. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
10. find 3 mob:cow with place:overworld; 2746 ticks; biome badlands or bamboo_jungle or birch_forest or dappled_forest or 21 others; light 9 to 15; on grass_block
11. kill 3 item:leather from 3 mob:cow, with other:hand; 240 ticks
12. craft 9 item:paper from 9 item:sugar_cane, with block:crafting_table; 180 ticks
13. craft 3 item:book from 9 item:paper, 3 item:leather; 60 ticks
14. craft 1 item:bookshelf from 6 item:oak_planks, 3 item:book, with block:crafting_table; 60 ticks

### anvil: 8521 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
4. find 31 block:iron_ore with place:overworld; 1550 ticks; height 0 to 64
5. find 24 block:oak_log with place:overworld; 1830 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
6. dig 24 item:oak_log from 24 block:oak_log, with other:hand; 1632 ticks
7. smelt 6300 other:heat from 21 item:oak_log
8. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
9. craft 4 item:stick from 2 item:oak_planks; 20 ticks
10. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
11. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
12. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
13. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
14. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
15. place 1 block:furnace from 1 item:furnace; 10 ticks
16. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
17. dig 31 item:raw_iron from 31 block:iron_ore, with item:stone_pickaxe; 961 ticks
18. smelt 31 item:iron_ingot from 31 item:raw_iron, 6200 other:heat, with block:furnace; 62 ticks; wait 6200
19. craft 3 item:iron_block from 27 item:iron_ingot, with block:crafting_table; 180 ticks
20. craft 1 item:anvil from 3 item:iron_block, 4 item:iron_ingot, with block:crafting_table; 60 ticks

### lead: 6602 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 1 block:oak_log with place:overworld; 855 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
4. dig 1 item:oak_log from 1 block:oak_log, with other:hand; 68 ticks
5. craft 4 item:oak_planks from 1 item:oak_log; 20 ticks
6. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
7. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
8. wait 1 other:dark with place:overworld; wait 6000
9. find 5 mob:spider with place:overworld, with other:dark; 2918 ticks; light 0 to 7
10. kill 5 item:string from 5 mob:spider, with other:hand; 550 ticks; danger 8
11. craft 2 item:lead from 5 item:string, with block:crafting_table; 60 ticks

### name_tag: 3089 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
4. find 1 block:iron_ore with place:overworld; 50 ticks; height 0 to 64
5. find 4 block:oak_log with place:overworld; 982 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
6. find 3 block:sugar_cane with place:overworld; 881 ticks
7. dig 3 item:sugar_cane from 3 block:sugar_cane, with other:hand; 24 ticks
8. dig 4 item:oak_log from 4 block:oak_log, with other:hand; 272 ticks
9. smelt 300 other:heat from 1 item:oak_log
10. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
11. craft 4 item:stick from 2 item:oak_planks; 20 ticks
12. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
13. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
14. craft 3 item:paper from 3 item:sugar_cane, with block:crafting_table; 60 ticks
15. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
16. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
17. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
18. place 1 block:furnace from 1 item:furnace; 10 ticks
19. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
20. dig 1 item:raw_iron from 1 block:iron_ore, with item:stone_pickaxe; 31 ticks
21. smelt 1 item:iron_ingot from 1 item:raw_iron, 200 other:heat, with block:furnace; 2 ticks; wait 200
22. craft 9 item:iron_nugget from 1 item:iron_ingot; 20 ticks
23. craft 1 item:name_tag from 1 item:iron_nugget, 1 item:paper; 20 ticks

### saddle: 5129 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
4. find 1 block:iron_ore with place:overworld; 50 ticks; height 0 to 64
5. find 4 block:oak_log with place:overworld; 982 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
6. dig 4 item:oak_log from 4 block:oak_log, with other:hand; 272 ticks
7. smelt 300 other:heat from 1 item:oak_log
8. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
9. craft 4 item:stick from 2 item:oak_planks; 20 ticks
10. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
11. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
12. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
13. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
14. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
15. place 1 block:furnace from 1 item:furnace; 10 ticks
16. find 3 mob:cow with place:overworld; 2746 ticks; biome badlands or bamboo_jungle or birch_forest or dappled_forest or 21 others; light 9 to 15; on grass_block
17. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
18. kill 3 item:leather from 3 mob:cow, with other:hand; 240 ticks
19. dig 1 item:raw_iron from 1 block:iron_ore, with item:stone_pickaxe; 31 ticks
20. smelt 1 item:iron_ingot from 1 item:raw_iron, 200 other:heat, with block:furnace; 2 ticks; wait 200
21. craft 1 item:saddle from 3 item:leather, 1 item:iron_ingot, with block:crafting_table; 60 ticks

### sponge: 91300 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 8 block:stone with place:overworld; 40 ticks; height 0 to 96
4. find 4 block:oak_log with place:overworld; 982 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
5. dig 4 item:oak_log from 4 block:oak_log, with other:hand; 272 ticks
6. smelt 300 other:heat from 1 item:oak_log
7. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
8. craft 4 item:stick from 2 item:oak_planks; 20 ticks
9. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
10. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
11. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
12. dig 8 item:cobblestone from 8 block:stone, with item:wooden_pickaxe; 248 ticks
13. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
14. place 1 block:furnace from 1 item:furnace; 10 ticks
15. find 1 place:monument with place:overworld; 85000 ticks; danger 55; under water; mobs elder_guardian or guardian
16. find 1 block:wet_sponge with place:monument; 40 ticks
17. dig 1 item:wet_sponge from 1 block:wet_sponge, with other:hand; 26 ticks
18. smelt 1 item:sponge from 1 item:wet_sponge, 200 other:heat, with block:furnace; 2 ticks; wait 200

### honey_bottle: 7240 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 8 block:stone with place:overworld; 40 ticks; height 0 to 96
4. find 3 block:sand with place:overworld; 18 ticks; height 32 to 80
5. dig 3 item:sand from 3 block:sand, with other:hand; 69 ticks
6. find 1 block:coal_ore with place:overworld; 66 ticks; height 0 to 96
7. find 1 block:poppy with place:overworld; 838 ticks
8. find 8 block:oak_log with place:overworld; 1152 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
9. dig 8 item:oak_log from 8 block:oak_log, with other:hand; 544 ticks
10. smelt 600 other:heat from 2 item:oak_log
11. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
12. craft 8 item:stick from 4 item:oak_planks; 40 ticks
13. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
14. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
15. find 2 block:bee_nest with place:overworld; 1856 ticks; biome birch_forest or cherry_grove or deep_dark or dripstone_caves or 7 others
16. wait 3 mob:bee with block:bee_nest; wait 1200
17. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
18. dig 8 item:cobblestone from 8 block:stone, with item:wooden_pickaxe; 248 ticks
19. dig 1 item:coal from 1 block:coal_ore, with item:wooden_pickaxe; 53 ticks
20. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
21. place 1 block:furnace from 1 item:furnace; 10 ticks
22. smelt 3 item:glass from 3 item:sand, 600 other:heat, with block:furnace; 6 ticks; wait 600
23. wait 1 block:bee_nest{honey_level=5} from 1 block:bee_nest, with mob:bee, with block:poppy; wait 6000
24. craft 1 item:campfire from 3 item:stick, 1 item:coal, 3 item:oak_log, with block:crafting_table; 60 ticks
25. place 1 block:campfire from 1 item:campfire; 10 ticks
26. craft 3 item:glass_bottle from 3 item:glass, with block:crafting_table; 60 ticks
27. use on block 1 item:honey_bottle from 1 block:bee_nest{honey_level=5}, 1 item:glass_bottle, with block:campfire; 10 ticks

### cake: 19793 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 3 block:dirt with place:overworld; 15 ticks; height 0 to 112
4. find 13 block:stone with place:overworld; 65 ticks; height 0 to 96
5. find 9 block:iron_ore with place:overworld; 450 ticks; height 0 to 64
6. find 2 block:sugar_cane with place:overworld; 816 ticks
7. dig 2 item:sugar_cane from 2 block:sugar_cane, with other:hand; 16 ticks
8. find 24 block:short_grass with place:overworld; 845 ticks
9. craft 2 item:sugar from 2 item:sugar_cane; 40 ticks
10. dig 3 item:wheat_seeds from 24 block:short_grass, with other:hand; 192 ticks
11. find 9 block:oak_log with place:overworld; 1194 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
12. find 1 mob:cow with place:overworld; 1851 ticks; biome badlands or bamboo_jungle or birch_forest or dappled_forest or 21 others; light 9 to 15; on grass_block
13. dig 9 item:oak_log from 9 block:oak_log, with other:hand; 612 ticks
14. smelt 1800 other:heat from 6 item:oak_log
15. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
16. craft 8 item:stick from 4 item:oak_planks; 40 ticks
17. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
18. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
19. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
20. dig 13 item:cobblestone from 13 block:stone, with item:wooden_pickaxe; 403 ticks
21. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
22. place 1 block:furnace from 1 item:furnace; 10 ticks
23. craft 1 item:stone_hoe from 2 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
24. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
25. dig 9 item:raw_iron from 9 block:iron_ore, with item:stone_pickaxe; 279 ticks
26. use on block 3 block:farmland from 3 block:dirt, with item:stone_hoe; 30 ticks
27. plant 3 block:wheat from 3 item:wheat_seeds, 3 block:farmland; 30 ticks
28. find 1 mob:chicken{variant=temperate} with place:overworld; 2387 ticks; biome birch_forest or dark_forest or flower_forest or forest or 4 others; light 9 to 15; on grass_block
29. wait 1 item:egg with mob:chicken{variant=temperate}; wait 9000
30. smelt 9 item:iron_ingot from 9 item:raw_iron, 1800 other:heat, with block:furnace; 18 ticks; wait 1800
31. craft 3 item:bucket from 9 item:iron_ingot, with block:crafting_table; 180 ticks
32. use on mob 3 item:milk_bucket from 3 item:bucket, with mob:cow; 30 ticks
33. wait 3 block:wheat{age=7} from 3 block:wheat; wait 28700
34. dig 3 item:wheat from 3 block:wheat{age=7}, with other:hand; 24 ticks
35. craft 1 item:cake from 3 item:milk_bucket, 2 item:sugar, 1 item:egg, 3 item:wheat, with block:crafting_table; 60 ticks

### white_concrete: 3500 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 1 block:water with place:overworld; 5 ticks; height 0 to 64
4. find 4 block:sand with place:overworld; 24 ticks; height 32 to 80
5. find 5 block:gravel with place:overworld; 28 ticks; height -64 to 80
6. dig 4 item:sand from 4 block:sand, with other:hand; 92 ticks
7. dig 4 item:gravel from 4.44 block:gravel, with other:hand; 116 ticks
8. find 4 block:oak_log with place:overworld; 982 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
9. find 21 block:firefly_bush with place:overworld; 1088 ticks
10. dig 4 item:oak_log from 4 block:oak_log, with other:hand; 272 ticks
11. craft 16 item:oak_planks from 4 item:oak_log; 80 ticks
12. craft 4 item:stick from 2 item:oak_planks; 20 ticks
13. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
14. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
15. craft 12 item:oak_slab from 6 item:oak_planks, with block:crafting_table; 120 ticks
16. craft 1 item:composter from 7 item:oak_slab, with block:crafting_table; 60 ticks
17. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
18. place 1 block:composter from 1 item:composter; 10 ticks
19. dig 21 item:firefly_bush from 21 block:firefly_bush, with other:hand; 168 ticks
20. use on block 1 block:composter{level=8} from 21 item:firefly_bush, with block:composter; 210 ticks
21. use on block 1 item:bone_meal from 1 block:composter{level=8}; 10 ticks
22. craft 1 item:white_dye from 1 item:bone_meal; 20 ticks
23. craft 8 item:white_concrete_powder from 1 item:white_dye, 4 item:sand, 4 item:gravel, with block:crafting_table; 60 ticks
24. place 1 block:white_concrete from 1 item:white_concrete_powder, with block:water; 10 ticks
25. dig 1 item:white_concrete from 1 block:white_concrete, with item:wooden_pickaxe; 35 ticks

### slime_ball: 5416 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 1 mob:slime with place:overworld; 5166 ticks; height -64 to 39; one chunk of 10
4. kill 1 item:slime_ball from 1 mob:slime, with other:hand; 130 ticks; danger 2

### redstone_torch: 2698 ticks

1. is 1 other:hand
2. is 1 place:overworld
3. find 11 block:stone with place:overworld; 55 ticks; height 0 to 96
4. find 5 block:oak_log with place:overworld; 1025 ticks; biome bamboo_jungle or cold_ocean or dark_forest or deep_cold_ocean or 27 others
5. find 3 block:iron_ore with place:overworld; 150 ticks; height 0 to 64
6. find 1 block:deepslate_redstone_ore with place:overworld; 103 ticks; height -64 to 0
7. dig 5 item:oak_log from 5 block:oak_log, with other:hand; 340 ticks
8. smelt 600 other:heat from 2 item:oak_log
9. craft 12 item:oak_planks from 3 item:oak_log; 60 ticks
10. craft 8 item:stick from 4 item:oak_planks; 40 ticks
11. craft 1 item:crafting_table from 4 item:oak_planks; 20 ticks
12. place 1 block:crafting_table from 1 item:crafting_table; 10 ticks
13. craft 1 item:wooden_pickaxe from 3 item:oak_planks, 2 item:stick, with block:crafting_table; 60 ticks
14. dig 11 item:cobblestone from 11 block:stone, with item:wooden_pickaxe; 341 ticks
15. craft 1 item:stone_pickaxe from 3 item:cobblestone, 2 item:stick, with block:crafting_table; 60 ticks
16. dig 3 item:raw_iron from 3 block:iron_ore, with item:stone_pickaxe; 93 ticks
17. craft 1 item:furnace from 8 item:cobblestone, with block:crafting_table; 60 ticks
18. place 1 block:furnace from 1 item:furnace; 10 ticks
19. smelt 3 item:iron_ingot from 3 item:raw_iron, 600 other:heat, with block:furnace; 6 ticks; wait 600
20. craft 1 item:iron_pickaxe from 3 item:iron_ingot, 2 item:stick, with block:crafting_table; 60 ticks
21. dig 4.5 item:redstone from 1 block:deepslate_redstone_ore, with item:iron_pickaxe; 31 ticks
22. craft 1 item:redstone_torch from 1 item:redstone, 1 item:stick; 20 ticks
