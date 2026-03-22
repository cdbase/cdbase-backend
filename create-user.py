#!/usr/bin/env python3
import bcrypt
import psycopg2
import uuid
import sys
from datetime import datetime

def hash_password(password):
    """Generate bcrypt hash with default cost (12)"""
    return bcrypt.hashpw(password.encode('utf-8'), bcrypt.gensalt()).decode('utf-8')

def create_user(username, email, password, full_name):
    """Create user in database"""
    # Database connection
    db_url = os.environ.get('DATABASE_URL', 'postgresql://dbflow_user:dbflow_password@localhost:5432/dbflow')
    
    try:
        conn = psycopg2.connect(db_url)
        cursor = conn.cursor()
        
        # Hash password
        hashed_password = hash_password(password)
        
        # Insert user
        user_id = str(uuid.uuid4())
        cursor.execute("""
            INSERT INTO users (id, username, email, password_hash, full_name, created_at, updated_at) 
            VALUES (%s, %s, %s, %s, %s, %s, %s)
        """, (user_id, username, email, hashed_password, full_name, datetime.now(), datetime.now()))
        
        conn.commit()
        print(f"✅ User created successfully!")
        print(f"📧 Email: {email}")
        print(f"👤 Username: {username}")
        print(f"🔑 Password: {password}")
        print(f"👤 Full Name: {full_name}")
        print(f"🆔 User ID: {user_id}")
        
    except Exception as e:
        print(f"❌ Error: {e}")
    finally:
        if conn:
            conn.close()

if __name__ == "__main__":
    if len(sys.argv) != 5:
        print("Usage: python3 create-user.py <username> <email> <password> <full_name>")
        print("Example: python3 create-user.py newuser newuser@example.com mypass123 'New User'")
        sys.exit(1)
    
    username, email, password, full_name = sys.argv[1:5]
    create_user(username, email, password, full_name)
