import java.io.PrintWriter;
import java.util.Locale;
import java.util.Map;
import java.util.Random;
import java.util.TreeMap;

import net.minecraft.SharedConstants;
import net.minecraft.core.HolderLookup;
import net.minecraft.core.registries.Registries;
import net.minecraft.resources.ResourceKey;
import net.minecraft.server.Bootstrap;
import net.minecraft.world.level.biome.BiomeSource;
import net.minecraft.world.level.biome.MultiNoiseBiomeSource;
import net.minecraft.world.level.biome.MultiNoiseBiomeSourceParameterList;
import net.minecraft.world.level.biome.MultiNoiseBiomeSourceParameterLists;
import net.minecraft.world.level.biome.NoiseBiomeResolver;
import net.minecraft.world.level.biome.TheEndBiomeSource;
import net.minecraft.world.level.levelgen.NoiseGeneratorSettings;
import net.minecraft.world.level.levelgen.RandomState;

/**
 * Walks through many worlds on paper and prints for each biome how much of the land it is, how far somebody goes until he
 * sees it, and at which height it lies. Only the climate is worked out, by the methods of the game. No world is made.
 *
 * "biome DIMENSION NAME top|under SHARE BLOCKS LOW HIGH". Under the ground each height is a walk of its own, and the line
 * is for the height where the biome is found soonest. Run through update.py, never by hand.
 */
public class Biomes {
    static final int WORLDS = 400; // by their seeds, 1 and on, so that the numbers are the same each time
    static final int FARTHEST = 40000;
    static final int STEP = 32;
    static final int SIGHT = 80; // to each side on the ground, as in knowledge/costs.py
    static final int SIGHT_UNDER = 16;
    static final int SKY = 320; // so high only the biomes of the surface are left
    static final int LOWEST = -56, HIGHEST = 104, LAYER = 16;
    static final double RARELY = 0.25; // of its share at the best height: what is less does not count for LOW and HIGH

    /** One biome at one height, over all walks. */
    static class Seen {
        long places, blocks;
        int walks;
    }

    static class Walks {
        final Map<String, Seen> seen = new TreeMap<>();
        long places, blocks;

        /** One walk, from the middle of the world or from a place outside, always straight on. */
        void walk(NoiseBiomeResolver biomes, int begin, double angle, int y, int sight, int besides) {
            Map<String, Integer> first = new TreeMap<>();
            double dx = Math.cos(angle), dz = Math.sin(angle);
            for (int at = 0; at < FARTHEST; at += STEP) {
                for (int side = -besides; side <= besides; side++) {
                    double off = side * sight / (double) besides;
                    int x = (int) ((begin + at) * dx - off * dz), z = (int) ((begin + at) * dz + off * dx);
                    String name = biomes.getNoiseBiome(x >> 2, y >> 2, z >> 2).unwrapKey().get().identifier().getPath();
                    seen.computeIfAbsent(name, k -> new Seen()).places++;
                    first.putIfAbsent(name, at);
                    places++;
                }
            }
            first.forEach((name, at) -> {
                Seen s = seen.get(name);
                s.walks++;
                s.blocks += at - FARTHEST; // who does not see it goes the whole way
            });
            blocks += FARTHEST;
        }

        /** How far it is: all blocks that were walked without it, for each time that it was found. */
        double far(Seen s) {
            return (blocks + s.blocks) / (double) s.walks;
        }

        double share(Seen s) {
            return s.places / (double) places;
        }
    }

    static String line(String where, String name, String kind, double share, double far, int low, int high) {
        return "biome " + where + " " + name + " " + kind + " " + String.format(Locale.ROOT, "%.3g %.0f", share, far) + " " + low + " " + high;
    }

    static void overworld(PrintWriter w, HolderLookup.Provider all) {
        BiomeSource source = noise(all, MultiNoiseBiomeSourceParameterLists.OVERWORLD);
        Walks top = new Walks();
        Map<Integer, Walks> under = new TreeMap<>();
        for (int seed = 1; seed <= WORLDS; seed++) {
            NoiseBiomeResolver biomes = source.createUncachedResolver(state(all, NoiseGeneratorSettings.OVERWORLD, seed));
            double angle = new Random(seed).nextDouble() * 2 * Math.PI;
            top.walk(biomes, 0, angle, SKY, SIGHT, 2);
            for (int y = LOWEST; y <= HIGHEST && seed % 4 == 0; y += LAYER) {
                under.computeIfAbsent(y, k -> new Walks()).walk(biomes, 0, angle, y, SIGHT_UNDER, 1);
            }
        }
        top.seen.forEach((name, s) -> w.println(line("overworld", name, "top", top.share(s), top.far(s), 0, 0)));
        Map<String, Integer> best = new TreeMap<>();
        under.forEach((y, walks) -> walks.seen.forEach((name, s) -> {
            Walks other = under.get(best.getOrDefault(name, y));
            if (!top.seen.containsKey(name) && walks.far(s) <= other.far(other.seen.get(name))) {
                best.put(name, y);
            }
        }));
        best.forEach((name, y) -> {
            Seen s = under.get(y).seen.get(name);
            double share = under.get(y).share(s);
            var often = under.keySet().stream().filter(k -> under.get(k).seen.containsKey(name)
                    && under.get(k).share(under.get(k).seen.get(name)) >= share * RARELY).toList();
            w.println(line("overworld", name, "under", share, under.get(y).far(s), often.getFirst() - LAYER / 2,
                    often.getLast() + LAYER / 2));
        });
    }

    static void other(PrintWriter w, HolderLookup.Provider all, String where, BiomeSource source,
            ResourceKey<NoiseGeneratorSettings> settings, int begin) {
        Walks top = new Walks();
        for (int seed = 1; seed <= WORLDS; seed++) {
            double angle = new Random(seed).nextDouble() * 2 * Math.PI;
            top.walk(source.createUncachedResolver(state(all, settings, seed)), begin, angle, 64, SIGHT, 2);
        }
        top.seen.forEach((name, s) -> w.println(line(where, name, "top", top.share(s), top.far(s), 0, 0)));
    }

    static BiomeSource noise(HolderLookup.Provider all, ResourceKey<MultiNoiseBiomeSourceParameterList> list) {
        return MultiNoiseBiomeSource.createFromPreset(
                all.lookupOrThrow(Registries.MULTI_NOISE_BIOME_SOURCE_PARAMETER_LIST).getOrThrow(list));
    }

    static RandomState state(HolderLookup.Provider all, ResourceKey<NoiseGeneratorSettings> settings, long seed) {
        return RandomState.createForTesting(all.lookupOrThrow(Registries.NOISE), seed,
                all.lookupOrThrow(Registries.NOISE_SETTINGS).getOrThrow(settings).value());
    }

    public static void main(String[] args) throws Exception {
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        HolderLookup.Provider all = Extract.registries();
        try (PrintWriter w = new PrintWriter(args[0], "UTF-8")) {
            overworld(w, all);
            BiomeSource nether = noise(all, MultiNoiseBiomeSourceParameterLists.NETHER);
            other(w, all, "the_nether", nether, NoiseGeneratorSettings.NETHER, 0);
            BiomeSource end = TheEndBiomeSource.create(all.lookupOrThrow(Registries.BIOME));
            other(w, all, "the_end", end, NoiseGeneratorSettings.END, 1200); // where the outer islands begin
        }
        System.exit(0);
    }
}
