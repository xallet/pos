import React from 'react';
import { StyleSheet, View, Text, TouchableOpacity } from 'react-native';
import { useVideoPlayer, VideoView } from 'expo-video';
import { IconSymbol } from './ui/icon-symbol';

interface VideoPlayerProps {
  videos: { id: string; video_url: string }[];
  initialIndex?: number;
  onClose: () => void;
  onLike?: (videoId: string) => void;
  onSavePin?: () => void;
}

export default function VideoPlayer({ videos, initialIndex = 0, onClose, onLike, onSavePin }: VideoPlayerProps) {
  const [currentIndex, setCurrentIndex] = React.useState(initialIndex);
  const player = useVideoPlayer(videos[currentIndex]?.video_url, (player) => {
    player.loop = true;
    player.play();
  });

  const nextVideo = () => {
    if (currentIndex < videos.length - 1) {
      setCurrentIndex(currentIndex + 1);
    }
  };

  const prevVideo = () => {
    if (currentIndex > 0) {
      setCurrentIndex(currentIndex - 1);
    }
  };

  return (
    <View style={styles.container}>
      <View style={styles.header}>
        <TouchableOpacity style={styles.closeButton} onPress={onClose}>
          <IconSymbol name="chevron.left.forwardslash.chevron.right" size={24} color="#fff" />
          <Text style={styles.closeText}>Close</Text>
        </TouchableOpacity>
      </View>
      
      <VideoView
        style={styles.video}
        player={player}
        allowsFullscreen
        allowsPictureInPicture
      />

      <View style={styles.sideActions}>
          <TouchableOpacity style={styles.actionButton} onPress={() => onLike && onLike(videos[currentIndex].id)}>
              <IconSymbol name="heart.fill" size={30} color="#fff" />
              <Text style={styles.actionText}>Like</Text>
          </TouchableOpacity>

          <TouchableOpacity style={styles.actionButton} onPress={onSavePin}>
              <IconSymbol name="map.fill" size={30} color="#fff" />
              <Text style={styles.actionText}>Save</Text>
          </TouchableOpacity>
      </View>

      {videos.length > 1 && (
          <View style={styles.navOverlay}>
              <TouchableOpacity onPress={prevVideo} disabled={currentIndex === 0} style={styles.navButton}>
                  {currentIndex > 0 && <IconSymbol name="chevron.right" size={40} color="#fff" style={{ transform: [{ rotate: '180deg' }] }} />}
              </TouchableOpacity>
              <TouchableOpacity onPress={nextVideo} disabled={currentIndex === videos.length - 1} style={styles.navButton}>
                  {currentIndex < videos.length - 1 && <IconSymbol name="chevron.right" size={40} color="#fff" />}
              </TouchableOpacity>
          </View>
      )}

      <View style={styles.overlay}>
          <Text style={styles.proofText}>Proof {currentIndex + 1} of {videos.length}</Text>
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  container: {
    flex: 1,
    backgroundColor: '#000',
    justifyContent: 'center',
  },
  header: {
    position: 'absolute',
    top: 50,
    left: 20,
    zIndex: 10,
  },
  closeButton: {
    flexDirection: 'row',
    alignItems: 'center',
    backgroundColor: 'rgba(0,0,0,0.5)',
    padding: 10,
    borderRadius: 20,
    gap: 8,
  },
  closeText: {
    color: '#fff',
    fontWeight: 'bold',
  },
  video: {
    width: '100%',
    height: '100%',
  },
  sideActions: {
      position: 'absolute',
      right: 20,
      bottom: 100,
      gap: 20,
      zIndex: 10,
  },
  actionButton: {
      alignItems: 'center',
      gap: 5,
  },
  actionText: {
      color: '#fff',
      fontSize: 12,
      fontWeight: 'bold',
  },
  navOverlay: {
      position: 'absolute',
      flexDirection: 'row',
      justifyContent: 'space-between',
      width: '100%',
      paddingHorizontal: 10,
      zIndex: 5,
  },
  navButton: {
      padding: 20,
  },
  overlay: {
      position: 'absolute',
      bottom: 40,
      left: 20,
      right: 20,
      alignItems: 'center',
  },
  proofText: {
      color: 'rgba(255,255,255,0.6)',
      fontSize: 12,
      letterSpacing: 2,
      textTransform: 'uppercase',
  }
});
