import java.io.PrintWriter;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

import net.minecraft.SharedConstants;
import net.minecraft.core.BlockPos;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.server.Bootstrap;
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
 */
public class Extract {
    static String boxes(VoxelShape shape) {
        List<String> out = new ArrayList<>();
        for (AABB b : shape.toAabbs()) {
            out.add(b.minX + "," + b.minY + "," + b.minZ + "," + b.maxX + "," + b.maxY + "," + b.maxZ);
        }
        return out.isEmpty() ? "-" : String.join(";", out);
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
        System.exit(0);
    }
}
