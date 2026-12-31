import { Text, View } from "nsh";

interface AvatarProps {
  color?: string;
  glyph?: string;
  size?: number;
}

export function Avatar(props: AvatarProps) {
  const size = props.size ?? 32;
  const radius = Math.round(size / 2);
  const fontSize = Math.max(11, Math.round(size * 0.46));

  return (
    <View
      class="items-center justify-center shrink-0"
      style={{
        width: size,
        height: size,
        borderRadius: radius,
        backgroundColor: props.color ?? "#3B82F6",
      }}
    >
      <Text
        class="font-semibold text-white"
        style={{ fontSize, lineHeight: fontSize + 2 }}
      >
        {props.glyph ?? "◉"}
      </Text>
    </View>
  );
}
