import java.io.PrintStream;
import java.util.TreeMap;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.server.Bootstrap;
import net.minecraft.SharedConstants;
import net.minecraft.world.entity.EntityType;

/** How wide and how high each kind of entity is when it is grown, as JSON. */
public class Bodies {
    public static void main(String[] args) throws Exception {
        PrintStream out = System.out; // the bootstrap takes it over for its log
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        var lines = new TreeMap<String, String>();
        for (EntityType<?> type : BuiltInRegistries.ENTITY_TYPE) {
            String name = BuiltInRegistries.ENTITY_TYPE.getKey(type).getPath();
            lines.put(name, "  \"" + name + "\": [" + type.getWidth() + ", " + type.getHeight() + "]");
        }
        try (PrintStream file = new PrintStream(args[0])) {
            file.println("{");
            file.println(String.join(",\n", lines.values()));
            file.println("}");
        }
        out.println(lines.size() + " bodies");
    }
}
