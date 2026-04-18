# 🖼️ Image Worker

Server upload hình ảnh hiệu năng cao với Go + Fiber.

## ✨ Tính năng

- Upload 1 hoặc nhiều ảnh (1 API duy nhất)
- Tự động resize & tạo thumbnail
- UUID filename, sắp xếp theo ngày
- Bảo mật: API Key, Rate Limit, Magic Bytes validation
- Tốc độ: ~275ms/ảnh
- **Docs UI**: Trang test upload tại `/`

## 🚀 Chạy server

```bash
# Cài Go: https://go.dev/dl/

# Clone & chạy
cp env.example .env   # Sửa API_KEY
go mod tidy
go run .
```

Server chạy tại: `http://localhost:3070`

## 📡 API

### Upload ảnh

```bash
POST /api/upload
Header: X-API-Key: your-key
Body: form-data, field "images" (1 hoặc nhiều file)
```

**Response (1 ảnh):**
```json
{
  "success": true,
  "url": "http://localhost:3070/uploads/2025/12/09/uuid.jpg",
  "thumb": "http://localhost:3070/uploads/2025/12/09/thumbs/uuid_thumb.jpg",
  "id": "uuid",
  "size": 125432,
  "width": 1920,
  "height": 1080
}
```

**Response (nhiều ảnh):**
```json
{
  "success": true,
  "count": 3,
  "files": [...]
}
```

### Xóa ảnh

```bash
DELETE /api/upload/:id
Header: X-API-Key: your-key
```

### Xem ảnh

```bash
GET /uploads/2025/12/09/uuid.jpg        # Ảnh gốc
GET /uploads/2025/12/09/thumbs/uuid_thumb.jpg  # Thumbnail
```

### Health check

```bash
GET /api/health
```

## ⚙️ Cấu hình (.env)

```env
PORT=3070
API_KEY=your-secret-key
BASE_URL=http://localhost:3070
MAX_WIDTH=1920
MAX_HEIGHT=1920
QUALITY=85
CREATE_THUMB=true
THUMB_WIDTH=400
RATE_LIMIT=100
```

## 🐳 Deploy với Docker

```bash
cp env.example .env
docker-compose up -d
```

## 📱 Sử dụng trong Flutter

```dart
final formData = FormData.fromMap({
  'images': await MultipartFile.fromFile(file.path),
});

final response = await Dio().post(
  'https://your-domain.com/api/upload',
  data: formData,
  options: Options(headers: {'X-API-Key': 'your-key'}),
);

final imageUrl = response.data['url'];
```

## 📄 License

MIT
